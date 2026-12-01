package containerenv

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// The engine resolves immutable IDs and enforces unique names just as the
// real engine does. A record failure occurs after the archive rename.
type memoryRestoreEngine struct {
	names       map[string]string
	failStorage string
	stored      string
	removed     []string
}

func (e *memoryRestoreEngine) inspectNamed(_ context.Context, name string) (*engineContainer, error) {
	if id := e.names[name]; id != "" {
		return &engineContainer{Name: name, ID: id}, nil
	}
	return nil, nil
}

func (e *memoryRestoreEngine) inspectContainer(ctx context.Context) (*engineContainer, error) {
	return e.inspectNamed(ctx, "active")
}

func (e *memoryRestoreEngine) recordStorage(_ context.Context, id string) error {
	if e.failStorage == id {
		return errors.New("cannot write storage.json")
	}
	e.stored = id
	return nil
}

func (e *memoryRestoreEngine) output(_ context.Context, args ...string) ([]byte, error) {
	for name, id := range e.names {
		if args[0] == "rename" && args[1] == id && e.names[args[2]] == "" {
			delete(e.names, name)
			e.names[args[2]] = id
			return nil, nil
		}
		if args[0] == "rm" && args[2] == id {
			e.removed = append(e.removed, id)
			delete(e.names, name)
			return nil, nil
		}
	}
	return nil, errors.New("engine operation refused")
}

func TestRestoreArchiveStorageCommitPreservesBothFilesystems(t *testing.T) {
	for _, mode := range []string{"storage-failure", "strict-swap", "foreign-holder", "changed-archive", "commit"} {
		t.Run(mode, func(t *testing.T) {
			e := &memoryRestoreEngine{names: map[string]string{"active": "A", "archive": "B"}, stored: "A"}
			expected, allowed := "B", "A"
			switch mode {
			case "storage-failure":
				e.failStorage = "B"
			case "strict-swap":
				allowed = ""
			case "foreign-holder":
				allowed = "N"
			case "changed-archive":
				expected = "X"
			}
			err := restoreStoppedArchive(t.Context(), e, "archive", "active", expected, allowed)
			if mode == "commit" {
				if err != nil || e.names["active"] != "B" || e.stored != "B" || !slices.Equal(e.removed, []string{"A"}) {
					t.Fatal(err, e)
				}
			} else if err == nil || e.names["active"] != "A" || e.names["archive"] != "B" || len(e.names) != 2 || e.stored != "A" || len(e.removed) != 0 {
				t.Fatal("uncommitted restore changed filesystems", err, e)
			}
		})
	}
}
