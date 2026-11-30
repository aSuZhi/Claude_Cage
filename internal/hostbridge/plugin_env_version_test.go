package hostbridge

import (
	"slices"
	"testing"
)

func TestPythonDirsSortNumericMinor(t *testing.T) {
	got := []string{"Python39", "Python311", "Python3-preview", "Python313", "Python312", "Python314t-arm64"}
	sortPythonDirs(got)
	if !slices.Equal(got, []string{"Python314t-arm64", "Python313", "Python312", "Python311", "Python39", "Python3-preview"}) {
		t.Fatal(got)
	}
}
