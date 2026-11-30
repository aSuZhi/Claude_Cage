package host

import (
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"testing"
	"unsafe"
)

func TestPublishedRecordAndDirectoryOnlyGrantCurrentSID(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	path := filepath.Join(dir, "record")
	if err := ReplacePrivate(path, []byte("test"), nil); err != nil {
		t.Fatal(err)
	}
	user, err := privateSID()
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{dir, path} {
		sd, err := windows.GetNamedSecurityInfo(file, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		acl, _, err := sd.DACL()
		if err != nil || acl == nil || acl.AceCount != 1 {
			t.Fatal("non-exclusive DACL", err)
		}
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, 0, &ace); err != nil {
			t.Fatal(err)
		}
		if !windows.EqualSid((*windows.SID)(unsafe.Pointer(&ace.SidStart)), user) {
			t.Fatal("unexpected trustee")
		}
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
