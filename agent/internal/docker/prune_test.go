package docker

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/build"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
)

type fakePruner struct {
	imgErr, cacheErr error
	cacheCalled      bool
	dangling         string
}

func (f *fakePruner) ImagesPrune(_ context.Context, a filters.Args) (image.PruneReport, error) {
	f.dangling = strings.Join(a.Get("dangling"), ",")
	return image.PruneReport{ImagesDeleted: make([]image.DeleteResponse, 2), SpaceReclaimed: 3 * 1024 * 1024}, f.imgErr
}

func (f *fakePruner) BuildCachePrune(context.Context, build.CachePruneOptions) (*build.CachePruneReport, error) {
	f.cacheCalled = true
	if f.cacheErr != nil {
		return nil, f.cacheErr
	}
	return &build.CachePruneReport{CachesDeleted: []string{"a"}, SpaceReclaimed: 1024 * 1024}, nil
}

func TestPruneDiskReportsWhatWasRemoved(t *testing.T) {
	f := &fakePruner{}
	got, err := pruneDisk(context.Background(), f, true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "removed 2 dangling images and 1 build cache records, reclaimed 4.0 MB" {
		t.Fatalf("got %q", got)
	}
	if f.dangling != "true" {
		t.Fatalf("image prune must be limited to dangling images, filter = %q", f.dangling)
	}
}

func TestPruneDiskSkipsBuildCacheWhenNotAsked(t *testing.T) {
	f := &fakePruner{}
	got, err := pruneDisk(context.Background(), f, false)
	if err != nil || f.cacheCalled {
		t.Fatalf("err=%v cacheCalled=%v", err, f.cacheCalled)
	}
	if got != "removed 2 dangling images, reclaimed 3.0 MB" {
		t.Fatalf("got %q", got)
	}
}

func TestPruneDiskFailureIsAFailure(t *testing.T) {
	if _, err := pruneDisk(context.Background(), &fakePruner{imgErr: errors.New("boom")}, true); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("image error not reported: %v", err)
	}
	f := &fakePruner{cacheErr: errors.New("cache boom")}
	_, err := pruneDisk(context.Background(), f, true)
	if err == nil || !strings.Contains(err.Error(), "cache boom") || !strings.Contains(err.Error(), "removed 2 dangling images") {
		t.Fatalf("cache error should report the completed image step: %v", err)
	}
}
