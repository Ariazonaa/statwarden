package api

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// scopeReadFailingStore fails the single-window read while writes keep working.
type scopeReadFailingStore struct {
	*MemStore
	fail bool
}

func (s *scopeReadFailingStore) GetMaintenance(ctx context.Context, id int64) (MaintenanceWindow, error) {
	if s.fail {
		return MaintenanceWindow{}, errStoreDown
	}
	return s.MemStore.GetMaintenance(ctx, id)
}

// An update that does not mention the scope keeps the stored one. When that
// scope could not be read, the update went ahead with the one derived from the
// monitor list, and an empty list means the whole fleet: a title edit during a
// short database error silenced every alert.
func TestAMaintenanceUpdateFailsWhenTheStoredScopeCannotBeRead(t *testing.T) {
	store := &scopeReadFailingStore{MemStore: NewMemStore()}
	h := newHarnessTweaked(t, func(o *Options) { o.Store = store })
	h.store = store.MemStore
	admin := h.setupAdmin()

	start, end := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	win, err := store.CreateMaintenance(t.Context(), MaintenanceWindow{
		Title: "Patch day", Active: true, Strategy: "single", Timezone: "UTC",
		StartsAt: &start, EndsAt: &end, AppliesToAll: false,
	})
	if err != nil {
		t.Fatalf("CreateMaintenance: %v", err)
	}

	store.fail = true
	rec := h.requestWith(http.MethodPut, fmt.Sprintf("/api/v1/maintenance/%d", win.ID), map[string]any{
		"title": "Patch day (renamed)", "strategy": "single", "timezone": "UTC",
		"starts_at": start, "ends_at": end, "monitor_ids": []int64{},
	}, admin)
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("update without a readable scope = %d, want 500; body %s", rec.Code, rec.Body.String())
	}
	got, err := store.MemStore.GetMaintenance(t.Context(), win.ID)
	if err != nil {
		t.Fatalf("GetMaintenance: %v", err)
	}
	if got.AppliesToAll || got.Title != "Patch day" {
		t.Fatalf("window = %q, applies to all %v; want it untouched", got.Title, got.AppliesToAll)
	}
}
