package server

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homestead/internal/cert"
	"homestead/internal/discover"
	"homestead/internal/docker"
	"homestead/internal/doctor"
	"homestead/internal/monitor"
	"homestead/internal/operation"
	"homestead/internal/scheduler"
	"homestead/internal/store"
)

func box(name, project, service, state, status string) docker.Container {
	return docker.Container{Names: []string{name}, State: state, Status: status,
		Labels: map[string]string{docker.LabelProject: project, docker.LabelService: service}}
}

type hostFixture struct {
	*hostHealth
	list    []docker.Container
	listErr error
	mounts  []discover.Mount
	jobList []scheduler.Status
	report  cert.RenewalReport
	doctor  []doctor.Check
	clock   time.Time
}

func newHostFixture(t *testing.T) *hostFixture {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f := &hostFixture{clock: time.Now(), mounts: []discover.Mount{{Mountpoint: "/", Accessible: true, TotalBytes: 100 << 30, AvailBytes: 50 << 30}}}
	f.hostHealth = &hostHealth{st: st, catalogDir: "../../catalog",
		installed:  func(n string) (bool, error) { return n == "memos", nil },
		containers: func(context.Context) ([]docker.Container, error) { return f.list, f.listErr },
		discover:   func() (discover.Storage, error) { return discover.Storage{Mounts: f.mounts}, nil },
		jobs:       func() ([]scheduler.Status, error) { return f.jobList, nil },
		certs:      func() (cert.RenewalReport, error) { return f.report, nil },
		checks:     func() []doctor.Check { return f.doctor },
		now:        func() time.Time { return f.clock },
	}
	return f
}

func (f *hostFixture) measure(t *testing.T) map[string]monitor.Report {
	t.Helper()
	f.clock = f.clock.Add(healthEvery)
	out, err := f.reports(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (f *hostFixture) keys(t *testing.T) string {
	t.Helper()
	list, err := f.targets(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range list {
		if m.Type != "push" || m.Name == "" {
			t.Fatalf("target = %+v", m)
		}
		if name, ok := strings.CutPrefix(m.Key, containerKey); ok {
			out = append(out, name)
		}
	}
	if len(list)-len(out) != 5 {
		t.Fatalf("health monitors = %+v", list)
	}
	return strings.Join(out, " ")
}

func TestContainersGetAMonitorOnceSettled(t *testing.T) {
	f := newHostFixture(t)
	oneOff := box("blog-run-1", "blog", "job", "running", "Up 2 hours")
	oneOff.Labels[docker.LabelOneOff] = "True"
	f.list = []docker.Container{
		box("memos-memos", "memos", "memos", "running", "Up 3 days"),
		box(docker.CaddyContainerName, "", "", "running", "Up 3 days"),
		oneOff,
		box("blog", "blog", "web", "running", "Up 10 minutes (healthy)"),
		box("plex", "", "", "running", "Up About an hour"),
		box("build", "", "", "running", "Up 9 minutes"),
		box("job", "", "", "running", "Up Less than a second"),
		box("fresh", "", "", "running", "Up About a minute"),
		box("old", "", "", "exited", "Exited (0) 5 weeks ago"),
	}
	if got := f.keys(t); got != "blog plex" {
		t.Fatalf("monitored = %q", got)
	}
	// One with a monitor keeps it while stopped, and loses it when removed.
	if _, err := f.st.DB().Exec(`INSERT INTO monitor_states (ref, name, type, managed, status, since) VALUES ('container:old', 'old', 'push', 1, 'up', '')`); err != nil {
		t.Fatal(err)
	}
	if got := f.keys(t); got != "blog old plex" {
		t.Fatalf("monitored = %q", got)
	}
	r := f.measure(t)
	if !r["container:blog"].Up || r["container:old"].Up || !strings.Contains(r["container:old"].Text, "exited") {
		t.Fatalf("reports = %+v", r)
	}
	f.list = f.list[:len(f.list)-1]
	if got := f.keys(t); got != "blog plex" {
		t.Fatalf("after removal = %q", got)
	}
	f.listErr = errors.New("no socket")
	if _, err := f.targets(t.Context()); err == nil {
		t.Fatal("an unreadable engine reads as no containers")
	}
	if _, err := f.reports(t.Context()); err == nil {
		t.Fatal("an unreadable engine was reported as fine")
	}
}

func TestContainerReport(t *testing.T) {
	for status, up := range map[string]bool{"Up 2 hours": true, "Up 2 hours (healthy)": true, "Up 5 seconds (health: starting)": true, "Up 2 hours (unhealthy)": false} {
		if got := containerReport(box("x", "", "", "running", status)); got.Up != up {
			t.Errorf("%s = %+v", status, got)
		}
	}
}

func TestServerHealth(t *testing.T) {
	f := newHostFixture(t)
	f.list = []docker.Container{box("memos-memos", "memos", "memos", "running", "Up 3 days")}
	health := []string{healthContainers, healthDisk, healthBackup, healthCertificates, healthDoctor}
	bad := func(want map[string]string) {
		t.Helper()
		r := f.measure(t)
		for _, key := range health {
			if text, down := want[key]; r[key].Up == down || !strings.Contains(r[key].Text, text) {
				t.Errorf("%s = %+v, want down=%v %q", key, r[key], down, text)
			}
		}
	}
	bad(nil)

	// Advice, a due renewal and a disabled job's old error do not alert.
	f.doctor = []doctor.Check{{Name: "memory", Title: "Memory", Status: doctor.StatusWarn, Detail: "low"}}
	f.report.Certificates = []cert.RenewalStatus{{Certificate: "home", Status: cert.RenewalDue}}
	f.jobList = []scheduler.Status{{ID: "backup:memos", LastError: "old"}, {ID: "cert:home", Enabled: true, LastError: "not a backup"}}
	bad(nil)

	f.list[0].State, f.list[0].Status = "exited", "Exited (1)"
	f.mounts[0].AvailBytes = 2 << 30
	f.mounts = append(f.mounts, discover.Mount{Mountpoint: "/mnt/other", Accessible: true, TotalBytes: 9, AvailBytes: 0})
	if _, err := f.st.DB().Exec(`INSERT INTO storage_assignments (class, mountpoint, actor, created_at) VALUES ('backups', '/mnt/usb', 'owner', '2026-12-22T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	f.report.Certificates[0] = cert.RenewalStatus{Certificate: "home", Status: cert.RenewalDue, Attempts: 1, LastError: "the CA refused"}
	f.jobList = []scheduler.Status{{ID: "backup:memos", Enabled: true, LastError: "no backup storage"}, {ID: auditCopyJobID, Enabled: true, LastError: "disk full"}}
	f.doctor = []doctor.Check{
		{Name: "root-disk", Title: "Root", Status: doctor.StatusFail, Detail: "told under disk space"},
		{Name: "local-ca", Title: "CA", Status: doctor.StatusFail, Detail: "expires soon"},
		{Name: "audit-chain", Title: "Audit log", Status: doctor.StatusFail, Detail: "broken"},
	}
	bad(map[string]string{healthContainers: "memos is exited", healthDisk: "/mnt/usb is not mounted. / has 2 GiB left.",
		healthBackup: "memos: no backup storage. audit log copy: disk full.", healthCertificates: "home: the CA refused. local-ca: expires soon.",
		healthDoctor: "Audit log: broken."})
	if r := f.measure(t); strings.Contains(r[healthDoctor].Text, "disk") || strings.Contains(r[healthDisk].Text, "other") {
		t.Errorf("told twice or about a disk not in use: %+v", r)
	}
}

func TestAFailedBackupOperationIsReported(t *testing.T) {
	f := newHostFixture(t)
	res, err := f.st.DB().Exec(`INSERT INTO operations (type, status, created_at, updated_at) VALUES ('backup.job', ?, '', '')`, string(operation.StatusFailed))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	f.jobList = []scheduler.Status{{ID: "backup:memos", Enabled: true, LastOperationID: id}}
	if r := f.measure(t)[healthBackup]; r.Up || !strings.Contains(r.Text, "failed in operation") {
		t.Fatalf("backup = %+v", r)
	}
}

func TestSlowChecksRunEveryTenMinutes(t *testing.T) {
	f := newHostFixture(t)
	runs := 0
	f.checks = func() []doctor.Check { runs++; return nil }
	f.measure(t)
	f.clock = f.clock.Add(time.Minute)
	if _, err := f.reports(t.Context()); err != nil || runs != 1 {
		t.Fatalf("runs = %d, %v", runs, err)
	}
	f.measure(t)
	if runs != 2 {
		t.Fatalf("runs = %d", runs)
	}
}

func TestALongReportIsCut(t *testing.T) {
	if r := problems([]string{strings.Repeat("ä", 400)}); r.Up || len([]rune(r.Text)) != 251 {
		t.Fatalf("report = %+v", r)
	}
}
