package server

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homestead/internal/doctor"
	"homestead/internal/store"
	"homestead/internal/update"
)

func TestRetainedDataDoctorCheck(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	check := retainedDataDoctorCheck(st)
	if got := check(); len(got) != 0 {
		t.Fatalf("empty = %+v", got)
	}
	exp := time.Date(2027, 1, 3, 12, 0, 0, 0, time.UTC)
	if err := update.RecordRetained(st, update.Retained{Package: "photos", Service: "postgresql", Engine: "postgres", OldMajor: 16, NewMajor: 17,
		DataDir: "/srv/photos/postgres", Path: "/srv/photos/postgres.postgres16-202612201305", SizeBytes: 3 << 30,
		CreatedAt: exp.Add(-14 * 24 * time.Hour), ExpiresAt: exp}); err != nil {
		t.Fatal(err)
	}
	got := check()
	if len(got) != 1 || got[0].Status != doctor.StatusOK || got[0].Name != "retained-database-data" ||
		!strings.Contains(got[0].Detail, "photos/postgresql") || !strings.Contains(got[0].Detail, "3.0 GiB") ||
		!strings.Contains(got[0].Detail, "/srv/photos/postgres.postgres16-202612201305") || !strings.Contains(got[0].Detail, "2027-01-0") {
		t.Fatalf("check = %+v", got)
	}
	doctor.Annotate(got)
	if got[0].Group != doctor.GroupStorage || got[0].Fix == nil {
		t.Fatalf("annotated = %+v", got[0])
	}
}
