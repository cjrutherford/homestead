package server

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"homestead/internal/catalog"
	"homestead/internal/cert"
	"homestead/internal/discover"
	"homestead/internal/docker"
	"homestead/internal/doctor"
	"homestead/internal/layout"
	"homestead/internal/monitor"
	"homestead/internal/operation"
	"homestead/internal/scheduler"
	"homestead/internal/storage"
	"homestead/internal/store"
)

// Containers and server health (S570, ADR-071 §3). Homestead measures these
// and reports them to push monitors, so Uptime Kuma needs no Docker socket.

const (
	healthContainers   = "health:containers"
	healthDisk         = "health:disk"
	healthBackup       = "health:backup"
	healthCertificates = "health:certificates"
	healthDoctor       = "health:doctor"
	containerKey       = "container:"
)

// healthEvery is how often the slower checks run. Containers are read on
// every run.
const healthEvery = 10 * time.Minute

// The names are singular, so an alert reads "Disk space needs attention".
func healthTargets() []monitor.Target {
	return []monitor.Target{
		{Key: healthContainers, Name: "App container", Type: "push"},
		{Key: healthDisk, Name: "Disk space", Type: "push"},
		{Key: healthBackup, Name: "Backup", Type: "push"},
		{Key: healthCertificates, Name: "Certificate renewal", Type: "push"},
		{Key: healthDoctor, Name: "System check", Type: "push"},
	}
}

// hostContainers are the containers with a monitor of their own, by name. An
// installed app's containers are covered by health:containers, the edge by the
// dashboard's monitor, and a one-off compose run is not a service.
func hostContainers(all []docker.Container, installed func(string) (bool, error)) (map[string]docker.Container, error) {
	apps := map[string]bool{}
	out := map[string]docker.Container{}
	for _, c := range all {
		if len(c.Names) == 0 || c.Names[0] == docker.CaddyContainerName || strings.EqualFold(c.Labels[docker.LabelOneOff], "true") {
			continue
		}
		if project := c.Labels[docker.LabelProject]; project != "" {
			ours, seen := apps[project]
			if !seen {
				var err error
				if ours, err = installed(project); err != nil {
					return nil, err
				}
				apps[project] = ours
			}
			if ours {
				continue
			}
		}
		out[c.Names[0]] = c
	}
	return out, nil
}

// containerTargets are the monitors for those containers. A new one must have
// run for ten minutes, so builds and other short jobs get none; one that has a
// monitor keeps it until the container is removed.
func containerTargets(containers map[string]docker.Container, monitored map[string]bool) []monitor.Target {
	var out []monitor.Target
	for _, name := range slices.Sorted(maps.Keys(containers)) {
		if key := containerKey + name; monitored[key] || settledContainer(containers[name]) {
			out = append(out, monitor.Target{Key: key, Name: name, Type: "push"})
		}
	}
	return out
}

var shortUptime = regexp.MustCompile(`^Up (?:.*second|About a minute|[0-9] minutes)`)

// settledContainer reads Docker's own uptime text ("Up 3 minutes (healthy)").
func settledContainer(c docker.Container) bool {
	return c.State == "running" && !shortUptime.MatchString(c.Status)
}

// containerReport is up while the container runs and is not unhealthy.
func containerReport(c docker.Container) monitor.Report {
	switch {
	case c.State != "running":
		return monitor.Report{Text: "The container is not running: " + c.State + "."}
	case strings.Contains(c.Status, "unhealthy"):
		return monitor.Report{Text: "The container runs, but its own health check fails."}
	}
	return monitor.Report{Up: true}
}

// problems makes a report that is up when nothing is wrong.
func problems(list []string) monitor.Report {
	const longest = 250
	text := strings.Join(list, " ")
	if r := []rune(text); len(r) > longest {
		text = string(r[:longest]) + "…"
	}
	return monitor.Report{Up: len(list) == 0, Text: text}
}

// hostHealth measures the push monitors.
type hostHealth struct {
	st         *store.Store
	catalogDir string
	installed  func(string) (bool, error)
	containers func(context.Context) ([]docker.Container, error)
	discover   func() (discover.Storage, error)
	jobs       func() ([]scheduler.Status, error)
	certs      func() (cert.RenewalReport, error)
	// checks is Doctor's cheap report.
	checks func() []doctor.Check
	now    func() time.Time

	slowAt time.Time
	slow   map[string]monitor.Report
}

// targets are the push monitors that should exist.
func (h *hostHealth) targets(ctx context.Context) ([]monitor.Target, error) {
	all, err := h.containers(ctx)
	if err != nil {
		return nil, fmt.Errorf("the container engine could not be asked: %w", err)
	}
	own, err := hostContainers(all, h.installed)
	if err != nil {
		return nil, err
	}
	monitored := map[string]bool{}
	rows, err := h.st.DB().Query(`SELECT ref FROM monitor_states WHERE managed = 1`)
	if err != nil {
		return nil, fmt.Errorf("read monitors: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			return nil, fmt.Errorf("read monitors: %w", err)
		}
		monitored[ref] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read monitors: %w", err)
	}
	return append(healthTargets(), containerTargets(own, monitored)...), nil
}

// reports runs under the monitor service's lock, so the cache needs none.
func (h *hostHealth) reports(ctx context.Context) (map[string]monitor.Report, error) {
	all, err := h.containers(ctx)
	if err != nil {
		return nil, fmt.Errorf("the container engine could not be asked: %w", err)
	}
	own, err := hostContainers(all, h.installed)
	if err != nil {
		return nil, err
	}
	out := map[string]monitor.Report{}
	for name, c := range own {
		out[containerKey+name] = containerReport(c)
	}
	if out[healthContainers], err = h.appContainers(ctx, all); err != nil {
		return nil, err
	}
	if now := h.now(); h.slow == nil || now.Sub(h.slowAt) >= healthEvery {
		checks := h.checks()
		h.slow = map[string]monitor.Report{
			healthDisk: h.disk(), healthBackup: h.backup(), healthCertificates: h.certificates(checks), healthDoctor: systemReport(checks),
		}
		h.slowAt = now
	}
	for key, r := range h.slow {
		out[key] = r
	}
	return out, nil
}

// appContainers finds installed apps with a container that does not run or
// is unhealthy. An app Homestead is changing is left out.
func (h *hostHealth) appContainers(ctx context.Context, all []docker.Container) (monitor.Report, error) {
	entries, err := catalog.Load(h.catalogDir)
	if err != nil {
		return monitor.Report{}, fmt.Errorf("catalog unavailable: %w", err)
	}
	ops := operation.New(h.st)
	listed := &lazyContainers{done: true, list: all}
	var bad []string
	for _, name := range entries.Names() {
		if ok, err := h.installed(name); err != nil {
			return monitor.Report{}, err
		} else if !ok {
			continue
		}
		m, err := entries.Get(name)
		if err != nil {
			return monitor.Report{}, err
		}
		for _, c := range probeAppContainers(ctx, listed, m) {
			if c.Status != doctor.StatusFail {
				continue
			}
			busy, err := ops.Changing(name, alertSettle, h.now())
			if err != nil {
				return monitor.Report{}, err
			}
			if !busy {
				bad = append(bad, m.Title+": "+c.Detail+".")
			}
		}
	}
	return problems(bad), nil
}

// disk checks the system disk and the disks the owner assigned, with
// Doctor's own limit. Other disks can be full on purpose.
func (h *hostHealth) disk() monitor.Report {
	found, err := h.discover()
	if err != nil {
		return problems([]string{"The disks could not be read: " + err.Error()})
	}
	var bad []string
	paths := []string{"/", layout.LibDir.Path, layout.StacksDir.Path}
	assigned, err := storage.NewAssignments(h.st).List()
	if err != nil {
		return problems([]string{"The storage settings could not be read: " + err.Error()})
	}
	for _, a := range assigned {
		// An unmounted disk's path falls back to the one above it.
		if m, ok := found.FindMount(a.Mountpoint); !ok || m.Mountpoint != a.Mountpoint {
			if gone := a.Mountpoint + " is not mounted."; !slices.Contains(bad, gone) {
				bad = append(bad, gone)
			}
			continue
		}
		paths = append(paths, a.Mountpoint)
	}
	seen := map[string]bool{}
	for _, path := range paths {
		m, ok := found.FindMount(path)
		if !ok || seen[m.Mountpoint] {
			continue
		}
		seen[m.Mountpoint] = true
		switch {
		case !m.Accessible:
			bad = append(bad, m.Mountpoint+" cannot be read.")
		case m.TotalBytes > 0 && int64(m.AvailBytes) < doctor.WarnRootBytes:
			bad = append(bad, fmt.Sprintf("%s has %d GiB left.", m.Mountpoint, m.AvailBytes>>30))
		}
	}
	return problems(bad)
}

// backup looks at the last run of every scheduled backup and of the audit
// log's copy.
func (h *hostHealth) backup() monitor.Report {
	jobs, err := h.jobs()
	if err != nil {
		return problems([]string{"The backup schedule could not be read: " + err.Error()})
	}
	ops := operation.New(h.st)
	var bad []string
	for _, j := range jobs {
		name, ok := strings.CutPrefix(j.ID, "backup:")
		if j.ID == auditCopyJobID {
			name, ok = "audit log copy", true
		}
		if !ok || !j.Enabled {
			continue
		}
		reason := j.LastError
		if reason == "" && j.LastOperationID != 0 {
			if op, err := ops.Get(j.LastOperationID); err == nil && op.Status == operation.StatusFailed {
				reason = "failed in operation " + strconv.FormatInt(op.ID, 10)
			}
		}
		if reason != "" {
			bad = append(bad, name+": "+strings.TrimSuffix(reason, ".")+".")
		}
	}
	return problems(bad)
}

// certificates lists what will not renew by itself. A certificate that is
// merely due is not a problem: it renews on its own.
func (h *hostHealth) certificates(checks []doctor.Check) monitor.Report {
	var bad []string
	report, err := h.certs()
	if err != nil {
		bad = append(bad, "The renewals could not be read: "+err.Error())
	}
	for _, c := range report.Certificates {
		if c.Status == cert.RenewalExpired || c.Status == cert.RenewalError || c.Status == cert.RenewalPlanRequired ||
			c.Attempts > 0 || c.AccountRecoveryRequired {
			reason := c.LastError
			if reason == "" {
				reason = c.Detail
			}
			bad = append(bad, c.Certificate+": "+strings.TrimSuffix(reason, ".")+".")
		}
	}
	for _, c := range checks {
		if c.Status == doctor.StatusFail && certificateCheck(c.Name) && !strings.HasPrefix(c.Name, "tls-renewal") {
			bad = append(bad, c.Name+": "+c.Detail+".")
		}
	}
	return problems(bad)
}

// systemReport lists Doctor's other failed checks. Warnings do not alert:
// many are advice that can stay open.
func systemReport(checks []doctor.Check) monitor.Report {
	var bad []string
	for _, c := range checks {
		if c.Status == doctor.StatusFail && !certificateCheck(c.Name) && c.Name != "root-disk" && c.Name != "storage" {
			bad = append(bad, c.Title+": "+c.Detail+".")
		}
	}
	return problems(bad)
}

func certificateCheck(name string) bool {
	for _, prefix := range []string{"tls-renewal", "local-ca", "local-leaf"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}
