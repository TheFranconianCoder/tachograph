package gitflow

import (
	"reflect"
	"testing"
)

func TestSortTagsSemver(t *testing.T) {
	tags := []string{
		"v1.2.3",
		"v1.10.0",
		"v1.2.3-rc.1",
		"v1.2.3-rc.2",
		"v1.2.3+build.7",
		"1.0.0",
		"nightly",
		"v2.0.0-alpha.1",
		"v2.0.0",
		"release-candidate",
	}
	sortTags(tags)
	want := []string{
		"v2.0.0",
		"v2.0.0-alpha.1",
		"v1.10.0",
		"v1.2.3",
		"v1.2.3+build.7",
		"v1.2.3-rc.2",
		"v1.2.3-rc.1",
		"1.0.0",
		"nightly",
		"release-candidate",
	}
	if !reflect.DeepEqual(tags, want) {
		t.Errorf("sortTags = %v, want %v", tags, want)
	}
}

func TestSortTagsLargeNumbers(t *testing.T) {
	tags := []string{"v1.2.999999999999999999999", "v1.2.3", "v1.10.0"}
	sortTags(tags)
	want := []string{"v1.10.0", "v1.2.999999999999999999999", "v1.2.3"}
	if !reflect.DeepEqual(tags, want) {
		t.Errorf("sortTags = %v, want %v", tags, want)
	}
}
