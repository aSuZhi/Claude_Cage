// Package cage supplies the configuration and network boundary of Claude Cage.
package cage

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/managedproxy"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
)

const ConfigEnv = "CLAUDE_CAGE_CONFIG"

func DefaultProfile(home string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(home, ".claude-cage-hardened")
	}
	return filepath.Join(home, ".claude-cage")
}

type Config struct {
	GuestProfile    *guestprofile.Profile `json:"-"`
	ProxyURL        string                `json:"proxy_url"`
	ProxyRevision   string                `json:"proxy_revision,omitempty"`
	DNSURL          string                `json:"dns_url"`
	Timezone        string                `json:"timezone"`
	Locale          string                `json:"locale"`
	BrowserLanguage string                `json:"browser_language"`
	ExitPolicy      ExitPolicy            `json:"exit_policy"`
	// DNS holds backup and bootstrap resolvers from dns.json beside this file.
	DNS DNSOptions `json:"-"`
	// TLSClientHelloSplit is loaded from workbench.json beside this file so
	// older versions with DisallowUnknownFields on config.json stay compatible.
	TLSClientHelloSplit bool `json:"-"`
}

func DefaultConfig() Config {
	return Config{ProxyURL: "socks5://127.0.0.1:17896", DNSURL: "https://1.1.1.1/dns-query", Timezone: "Etc/UTC", Locale: "en_US.UTF-8", BrowserLanguage: "en-US"}
}

var proxySecrets managedproxy.StoreReader

const proxyReference = "cage-managed://"

func managedReference(port int) string { return proxyReference + "127.0.0.1:" + strconv.Itoa(port) }

func (c Config) ForStorage() (Config, error) {
	if strings.HasPrefix(c.ProxyURL, proxyReference) {
		suffix := strings.TrimPrefix(c.ProxyURL, proxyReference+"127.0.0.1:")
		port, err := strconv.Atoi(suffix)
		if err != nil || port < 1024 || port > 65535 || c.ProxyURL != managedReference(port) {
			return Config{}, errors.New("代理引用格式无效")
		}
		return c, nil
	}
	u, err := url.Parse(c.ProxyURL)
	if err != nil {
		return Config{}, errors.New("invalid proxy endpoint")
	}
	if u.User != nil {
		if u.Scheme != "socks5" || u.Hostname() != "127.0.0.1" || u.User.Username() != "cage" || u.Port() == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return Config{}, errors.New("主配置不接受未经代理来源库管理的凭据")
		}
		c.ProxyURL = proxyReference + u.Host
	}
	return c, nil
}

func decodeConfig(b []byte) (Config, error) {
	var c Config
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return c, errors.New("invalid cage JSON configuration")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return c, errors.New("cage configuration must contain one JSON object")
	}
	return c, nil
}

func SaveConfig(path string, c Config) error {
	disk, err := c.ForStorage()
	if err != nil {
		return err
	}
	return host.WithPrivateLock(path+".lock", func() error {
		if err := checkConfigReference(path, c, disk); err != nil {
			return err
		}
		return writeConfigReference(path, disk)
	})
}
func checkConfigReference(path string, c, disk Config) error {
	if strings.HasPrefix(disk.ProxyURL, proxyReference) {
		p, err := proxySecrets.Load(filepath.Dir(path))
		if err != nil {
			return err
		}
		if disk.ProxyURL != managedReference(p.Port) || (c.ProxyURL != disk.ProxyURL && c.ProxyURL != p.Endpoint()) || c.ProxyRevision == "" || c.ProxyRevision != p.Revision {
			return errors.New("代理引用未匹配受保护来源库，请重新应用")
		}
	}
	return nil
}

func writeConfigReference(path string, c Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return replaceConfigBytes(path, c, append(b, '\n'))
}

func replaceConfigBytes(path string, c Config, raw []byte) error {
	_, err := replaceConfigBytesWithResult(path, c, raw)
	return err
}
func replaceConfigBytesWithResult(path string, c Config, raw []byte) (bool, error) {
	return host.ReplacePrivateWithResult(path, raw, func(check []byte) error {
		copy, err := decodeConfig(check)
		if err != nil || copy.ProxyURL != c.ProxyURL || copy.ProxyRevision != c.ProxyRevision {
			return errors.New("主配置写入核验失败")
		}
		return nil
	})
}
func Load(path string) (Config, error) { return loadConfigFile(path, false, nil) }

// Only the node manager may repair a split commit. It already revoked the
// old route before updating its source store. Never resolve a stale revision.
func LoadForProxyRepair(path string) (Config, error) { return loadConfigFile(path, true, nil) }

func readConfigBytes(path string) ([]byte, error) {
	f, err := host.OpenSharedRead(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (64<<10)+1))
	if err == nil && len(raw) > 64<<10 {
		err = errors.New("cage configuration too large")
	}
	if err != nil {
		clear(raw)
		return nil, err
	}
	return raw, nil
}

func loadConfigFile(path string, repair bool, digest *[32]byte) (Config, error) {
	read := func() (Config, error) {
		raw, err := readConfigBytes(path)
		if err != nil {
			return Config{}, err
		}
		defer clear(raw)
		if digest != nil {
			*digest = sha256.Sum256(raw)
		}
		return decodeConfig(raw)
	}
	c, err := read()
	if err != nil {
		return Config{}, err
	}
	disk, err := c.ForStorage()
	if err != nil {
		return Config{}, err
	}
	if disk.ProxyURL != c.ProxyURL {
		err = host.WithPrivateLock(path+".lock", func() error {
			var err error
			c, err = read()
			if err != nil {
				return err
			}
			disk, err = c.ForStorage()
			if err != nil || disk.ProxyURL == c.ProxyURL {
				return err
			}
			if err := c.Validate(); err != nil {
				return err
			}
			// Publish the source migration first. A crash here leaves the old
			// main config usable for a verified retry and creates no backup.
			p, err := proxySecrets.Load(filepath.Dir(path))
			if err != nil {
				return err
			}
			if p.Endpoint() != c.ProxyURL || p.Revision == "" || p.Revision != c.ProxyRevision {
				if repair {
					c.ProxyURL = DefaultConfig().ProxyURL
					return nil
				}
				return errors.New("旧代理凭据或版本与受保护来源库不一致，原配置已保留")
			}
			if err = writeConfigReference(path, disk); err != nil {
				return err
			}
			if digest != nil {
				c, err = read()
				return err
			}
			c = disk
			return nil
		})
		if err != nil {
			return Config{}, err
		}
	}
	if strings.HasPrefix(c.ProxyURL, proxyReference) {
		p, err := proxySecrets.Load(filepath.Dir(path))
		if err != nil {
			return Config{}, err
		}
		expected := managedReference(p.Port)
		if c.ProxyURL != expected || c.ProxyRevision == "" || c.ProxyRevision != p.Revision {
			if !repair {
				return Config{}, errors.New("代理引用或版本未匹配，外网保持关闭，请重新应用节点")
			}
			c.ProxyURL = DefaultConfig().ProxyURL
		} else {
			c.ProxyURL = p.Endpoint()
		}
	}
	c.ExitPolicy = c.ExitPolicy.Normalized()
	if err = c.Validate(); err != nil {
		return c, err
	}
	if c.DNS, err = loadDNSOptions(filepath.Dir(path)); err != nil {
		return c, err
	}
	c.TLSClientHelloSplit = loadTLSClientHelloSplit(filepath.Dir(path))
	c.GuestProfile, err = guestprofile.Load(filepath.Dir(path))
	return c, err
}

func loadTLSClientHelloSplit(dir string) bool {
	var prefs struct {
		TLSClientHelloSplit bool `json:"tls_client_hello_split"`
	}
	data, err := os.ReadFile(filepath.Join(dir, "workbench.json"))
	if err != nil || len(data) > 1<<20 || json.Unmarshal(data, &prefs) != nil {
		return false
	}
	return prefs.TLSClientHelloSplit
}

func (c Config) Validate() error {
	u, err := url.Parse(c.ProxyURL)
	if err != nil || u == nil {
		return errors.New("invalid proxy URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5" && u.Scheme != "socks5h" {
		return errors.New("proxy must use http, https or socks5")
	}
	// The proxy endpoint itself must not require the host DNS resolver.
	if net.ParseIP(u.Hostname()) == nil {
		return errors.New("proxy endpoint must be a numeric IP address; DNS bootstrap is not allowed")
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil || p < 1 || p > 65535 {
		return errors.New("proxy requires a valid explicit port")
	}
	if u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("proxy URL must not contain a path, query or fragment")
	}
	if _, err := validDoH(c.DNSURL); err != nil {
		return err
	}
	if err := c.DNS.Validate(); err != nil {
		return err
	}
	if c.Timezone == "" || c.Timezone == "Local" {
		return errors.New("timezone must be an explicit IANA name, e.g. Etc/UTC")
	}
	if _, err := time.LoadLocation(c.Timezone); err != nil {
		return errors.New("unknown cage timezone")
	}
	if !regexp.MustCompile(`^[A-Za-z]{2,3}_[A-Za-z]{2,3}\.UTF-8$`).MatchString(c.Locale) {
		return errors.New("locale must have the form en_US.UTF-8")
	}
	if !regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`).MatchString(c.BrowserLanguage) {
		return errors.New("invalid browser language tag")
	}
	return c.ExitPolicy.Validate()
}
