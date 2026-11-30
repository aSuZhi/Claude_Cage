package workbench

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/mobilelink"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxPairedPhones = 8
const phonePurpose = "workbench.mobile_pair.v1"

// UI-managed mobile enrollments on this host. CLI-managed devices keep their separate identities.
type phoneRecord struct {
	ID       string                 `json:"id,omitempty"`
	Seed     []byte                 `json:"Seed"`
	Pin      string                 `json:"Pin"`
	Relay    string                 `json:"Relay"`
	Lookup   string                 `json:"Lookup"`
	Admin    string                 `json:"Admin"`
	Device   *mobilelink.DeviceInfo `json:"device,omitempty"`
	PairedAt time.Time              `json:"paired_at,omitempty"`
}

type phoneStore struct {
	Version int           `json:"version"`
	Devices []phoneRecord `json:"devices"`
}

func legacyPhoneID(seed []byte) string {
	h := sha256.New()
	h.Write([]byte("cage-phone-id:"))
	h.Write(seed)
	return hex.EncodeToString(h.Sum(nil)[:12])
}

// Keep a single source of truth. Migrate an existing phones.json in place.
func phoneRecordFile(profile string) (host.SecretFile, error) {
	canonical := filepath.Join(profile, "mobile-paired-device.json")
	alias := filepath.Join(profile, "phones.json")
	_, a := os.Lstat(canonical)
	_, b := os.Lstat(alias)
	if a != nil && !os.IsNotExist(a) {
		return host.SecretFile{}, a
	}
	if b != nil && !os.IsNotExist(b) {
		return host.SecretFile{}, b
	}
	if a == nil && b == nil {
		return host.SecretFile{}, errors.New("发现两份手机配对记录，已保留原件，请核对备份")
	}
	path := canonical
	if b == nil {
		path = alias
	}
	return host.SecretFile{Path: path, Purpose: phonePurpose, Limit: 1 << 20, Validate: validatePhoneRecords}, nil
}

func validatePhoneRecords(b []byte) error {
	records, err := parsePhoneRecords(b)
	for i := range records {
		clear(records[i].Seed)
	}
	return err
}

// Legacy records may contain a local HTTP test relay. Retain it for removal;
// transport admission still requires an approved HTTPS origin.
func validStoredPhoneRelay(origin string) bool {
	if mobilelink.ValidRelayOrigin(origin) {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(origin, "#") {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return strings.EqualFold(u.Hostname(), "localhost") || ip != nil && ip.IsLoopback()
}

func parsePhoneRecords(b []byte) ([]phoneRecord, error) {
	var envelope struct {
		Devices json.RawMessage `json:"devices"`
	}
	var records []phoneRecord
	if json.Unmarshal(b, &envelope) == nil && len(envelope.Devices) > 0 {
		var store phoneStore
		if err := json.Unmarshal(b, &store); err != nil || store.Version != 2 || len(store.Devices) == 0 {
			return nil, errors.New("无法读取手机配对记录")
		}
		records = store.Devices
	} else {
		var single phoneRecord
		if err := json.Unmarshal(b, &single); err != nil {
			return nil, errors.New("无法读取手机配对记录")
		}
		records = []phoneRecord{single}
	}
	if len(records) > maxPairedPhones {
		return nil, errors.New("无法读取手机配对记录")
	}
	seenIDs := make(map[string]struct{}, len(records))
	seenLookups := make(map[string]struct{}, len(records))
	for i := range records {
		r := &records[i]
		if len(r.Seed) != ed25519.SeedSize || !validStoredPhoneRelay(r.Relay) || r.Lookup == "" {
			return nil, errors.New("无法读取手机配对记录")
		}
		if r.ID == "" {
			r.ID = legacyPhoneID(r.Seed)
		}
		if _, dup := seenIDs[r.ID]; dup {
			return nil, errors.New("无法读取手机配对记录")
		}
		if _, dup := seenLookups[r.Lookup]; dup {
			return nil, errors.New("无法读取手机配对记录")
		}
		seenIDs[r.ID] = struct{}{}
		seenLookups[r.Lookup] = struct{}{}
	}
	return records, nil
}
