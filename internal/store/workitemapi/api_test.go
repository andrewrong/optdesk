package workitemapi_test

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

// fakeStore keeps the items in memory.
type fakeStore map[workitemapi.Key]workitemapi.Item

var _ workitemapi.Store = fakeStore{}

func (f fakeStore) Insert(_ context.Context, items []workitemapi.Item) (int, error) {
	added := 0
	for _, it := range items {
		if _, ok := f[it.Key]; !ok {
			f[it.Key], added = it, added+1
		}
	}
	return added, nil
}

func (f fakeStore) Update(_ context.Context, items []workitemapi.Item) error {
	for _, it := range items {
		f[it.Key] = it
	}
	return nil
}

func (f fakeStore) Get(_ context.Context, key workitemapi.Key) (workitemapi.Item, bool, error) {
	it, ok := f[key]
	return it, ok, nil
}

func (fakeStore) Due(context.Context, time.Time, int) ([]workitemapi.Item, error) {
	return []workitemapi.Item{}, nil
}

func (fakeStore) Close() error { return nil }

func TestStoreContractInsertKeepsAStoredItem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var s workitemapi.Store = fakeStore{}
	key := workitemapi.Key{DatasetID: "d", SubjectKey: "s", Day: "2026-12-01"}
	for i, state := range []workitemapi.State{workitemapi.StateDone, workitemapi.StatePending} {
		if n, err := s.Insert(ctx, []workitemapi.Item{{Key: key, State: state}}); err != nil || n != 1-i {
			t.Fatalf("insert %d: added %d, %v", i, n, err)
		}
	}
	if it, ok, err := s.Get(ctx, key); err != nil || !ok || it.State != workitemapi.StateDone {
		t.Fatalf("get = %+v, %v, %v; want the first item", it, ok, err)
	}
}
