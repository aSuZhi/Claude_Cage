package durable

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

func syncDir(string) error { return nil }

// ReplaceFile atomically publishes a complete staging file on the same volume.
// A reader or file filter can temporarily withhold delete sharing. Retry the
// same source without truncating or unlinking the previous destination.
func ReplaceFile(temp, path string) error {
	from, err := windows.UTF16PtrFromString(temp)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(time.Second)
	for {
		err = windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
		if err == nil {
			return nil
		}
		if (!errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_LOCK_VIOLATION)) || !time.Now().Before(deadline) {
			return &os.LinkError{Op: "publish", Old: temp, New: path, Err: err}
		}
		time.Sleep(20 * time.Millisecond)
	}
}
