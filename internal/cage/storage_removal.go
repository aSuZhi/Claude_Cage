package cage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Persist the identity of every authorized name before unlinking anything.
// This separate file does not grow the settlement ledger with the size of a VM.
type coldObject struct {
	ID     string      `json:"id"`
	Type   fs.FileMode `json:"type,omitempty"`
	Size   int64       `json:"size,omitempty"`
	Time   int64       `json:"time,omitempty"`
	Change int64       `json:"change,omitempty"`
	Digest string      `json:"digest,omitempty"`
}

type coldPlan map[string]coldObject

// Unlinking a hard link updates ctime for its surviving aliases. Only when
// multiple names of the same file occur in this plan do we need a content
// witness; ordinary VM disks only require a metadata query.
func (p coldPlan) bindAliases(root *os.Root) error {
	counts := make(map[string]int)
	for _, obj := range p {
		if obj.Type.IsRegular() {
			counts[obj.ID]++
		}
	}
	hashes := make(map[string]string)
	for path, obj := range p {
		if !obj.Type.IsRegular() || counts[obj.ID] < 2 {
			continue
		}
		if hashes[obj.ID] == "" {
			sum, err := coldFileDigest(root, path, obj, obj.Change)
			if err != nil {
				return err
			}
			hashes[obj.ID] = sum
		}
		obj.Digest = hashes[obj.ID]
		p[path] = obj
	}
	return nil
}

func coldFileDigest(root *os.Root, path string, obj coldObject, change int64) (string, error) {
	f, err := root.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return "", errors.Join(errors.New("无法核实备份文件"), err)
	}
	id, err := storageDirectoryID(f)
	if err != nil || obj.ID != id {
		return "", errors.Join(errors.New("备份文件身份已变化"), err)
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, obj.Size+1))
	if err != nil || n != obj.Size {
		return "", errors.Join(errors.New("备份文件大小已变化"), err)
	}
	named, err := root.Lstat(path)
	if err != nil {
		return "", err
	}
	id, after, err := coldEntryStamp(root, path, named)
	if err != nil || id != obj.ID || after != change || !os.SameFile(st, named) {
		return "", errors.Join(errors.New("备份文件在核验期间已变化"), err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func coldPlanName(group string) string { return ".storage-delete-plan-" + group + ".json" }

func clearColdPlan(profile string, receipt storageReceipt) error {
	if receipt.PlanHash == "" {
		return nil
	}
	if len(receipt.Group) != 64 || strings.Trim(receipt.Group, "0123456789abcdef") != "" {
		return errors.New("删除意图标识无效")
	}
	if err := os.Remove(filepath.Join(profile, coldPlanName(receipt.Group))); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (p coldPlan) encode() ([]byte, string, error) {
	data, err := json.Marshal(p)
	if err != nil {
		return nil, "", err
	}
	h := sha256.Sum256(data)
	return data, hex.EncodeToString(h[:]), nil
}

func loadColdPlan(profile string, receipt storageReceipt) (coldPlan, error) {
	root, err := os.OpenRoot(profile)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	raw, err := readStorageMetadata(root, coldPlanName(receipt.Group), receipt.PlanSize)
	if err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, os.ErrNotExist
	}
	h := sha256.Sum256(raw)
	if int64(len(raw)) != receipt.PlanSize || hex.EncodeToString(h[:]) != receipt.PlanHash {
		return nil, errors.New("删除意图的载荷清单无法核实，已保留剩余文件")
	}
	var p coldPlan
	if err = json.Unmarshal(raw, &p); err != nil || p == nil {
		return nil, errors.New("删除意图的载荷清单损坏")
	}
	return p, nil
}

// Walk by pinned directories without following links. On a retry missing
// objects need no action, while new or replaced objects cannot be removed.
func (p coldPlan) walk(parent *os.Root, name, path, mount string, capture, remove bool) error {
	st, err := parent.Lstat(name)
	if err != nil {
		return err
	}
	id, change, err := coldEntryStamp(parent, name, st)
	if err != nil {
		return err
	}
	object := coldObject{ID: id, Type: st.Mode().Type(), Change: change}
	if !st.IsDir() {
		object.Size, object.Time = st.Size(), st.ModTime().UnixNano()
	}
	if capture {
		p[path] = object
	} else {
		saved, ok := p[path]
		if !ok || object.ID != saved.ID || object.Type != saved.Type || object.Size != saved.Size || object.Time != saved.Time {
			return errors.New("备份载荷在删除期间发生变化，已保留新增或替换的内容")
		}
		if object.Change != saved.Change {
			if saved.Digest == "" {
				return errors.New("备份文件在删除期间已修改")
			}
			digest, err := coldFileDigest(parent, name, object, change)
			if err != nil || digest != saved.Digest {
				return errors.Join(errors.New("备份文件在删除期间已修改"), err)
			}
		}
	}
	if st.Mode().Type() == os.ModeDir {
		dir, err := parent.OpenRoot(name)
		if err != nil {
			return err
		}
		defer dir.Close()
		pinnedID, currentMount, err := storageIDsAt(dir, ".")
		if err != nil || pinnedID != id || currentMount != mount {
			return errors.Join(errors.New("存储备份含有其他挂载或目录身份已变化"), err)
		}
		children, err := fs.ReadDir(dir.FS(), ".")
		if err != nil {
			return err
		}
		for _, child := range children {
			if err := p.walk(dir, child.Name(), filepath.Join(path, child.Name()), mount, capture, remove); err != nil {
				return err
			}
		}
		dir.Close()
	}
	if remove {
		now, err := parent.Lstat(name)
		if err != nil {
			return err
		}
		finalID, finalChange, err := coldEntryStamp(parent, name, now)
		if err != nil {
			return err
		}
		if id != finalID || change != finalChange || !os.SameFile(st, now) || now.Mode().Type() != object.Type ||
			!st.IsDir() && (now.Size() != object.Size || !now.ModTime().Equal(st.ModTime())) {
			return errors.New("备份载荷已变化，已中止清理")
		}
		return parent.Remove(name)
	}
	return nil
}
