package server

import (
	"fmt"
	"strings"
	"time"

	"homestead/internal/doctor"
	"homestead/internal/store"
	"homestead/internal/update"
)

// retainedDataDoctorCheck lists the old database data folders kept after a
// major upgrade with the date each is removed (S563). It is information,
// not a problem, so it never leaves ok; with none kept it reports nothing.
func retainedDataDoctorCheck(st *store.Store) func() []doctor.Check {
	return func() []doctor.Check {
		const name = "retained-database-data"
		rows, err := update.ListRetained(st)
		if err != nil {
			return []doctor.Check{{Name: name, Status: doctor.StatusWarn, Detail: "the kept old database data could not be listed: " + err.Error()}}
		}
		if len(rows) == 0 {
			return nil
		}
		lines := make([]string, 0, len(rows))
		for _, r := range rows {
			size := "size unknown"
			if r.SizeBytes > 0 {
				size = fmt.Sprintf("%.1f GiB", float64(r.SizeBytes)/(1<<30))
			}
			lines = append(lines, fmt.Sprintf("%s/%s (%s %d, %s) at %s, removed %s", r.Package, r.Service, r.Engine, r.OldMajor, size, r.Path, r.ExpiresAt.Local().Format(time.DateOnly)))
		}
		return []doctor.Check{{Name: name, Status: doctor.StatusOK,
			Detail: fmt.Sprintf("%d old database data folder(s) kept after a major upgrade: %s", len(rows), strings.Join(lines, "; "))}}
	}
}
