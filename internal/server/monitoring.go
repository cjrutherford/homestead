package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"homestead/internal/appsso"
	"homestead/internal/audit"
	"homestead/internal/catalog"
	"homestead/internal/docker"
	"homestead/internal/doctor"
	"homestead/internal/monitor"
	"homestead/internal/store"
)

// Automatic monitors (S567, ADR-071): one monitor per app on its edge
// upstream and one per public address, kept in Uptime Kuma.
//
//	GET  /api/v1/monitoring        -> monitor.Status
//	POST /api/v1/monitoring/plan   {"enabled"} -> monitor.Plan (read-only)
//	POST /api/v1/monitoring/apply  {"enabled","digest"} -> monitor.Status

// upstreamAccept: any answer that is not a server error means the app is
// running. Some apps answer 401 or 404 on the probed path by design.
var upstreamAccept = []string{"200-499"}

// publicAccept is stricter: 404 is what the edge says for an address that
// is no longer served. Redirects count, since most apps send to sign-in.
var publicAccept = []string{"200-399", "401", "403"}

// monitorTargets is the desired set: the group, the edge and its public
// address, and every installed app with a web address.
func monitorTargets(entries catalog.Catalog, installed func(string) (bool, error), routes []docker.Route) ([]monitor.Target, error) {
	out := []monitor.Target{monitor.Group()}
	for _, r := range routes {
		if r.Dashboard {
			// The edge redirects plain HTTP itself, so this answers while
			// the edge is up. It says nothing about the daemon: when that
			// is down no check runs at all.
			out = append(out, httpTarget("app:dashboard", "Homestead dashboard",
				"http://"+docker.CaddyContainerName+"/", string(r.DisplayHost()), upstreamAccept))
			break
		}
	}
	if server := docker.PublicServerName(routes); server != "" {
		out = append(out, publicTarget("dashboard", "Homestead dashboard", "https://"+string(server)+"/"))
	}
	for _, name := range entries.Names() {
		if name == monitor.Package {
			continue // Homestead sees for itself when Kuma does not answer.
		}
		ok, err := installed(name)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		m, err := entries.Get(name)
		if err != nil {
			return nil, err
		}
		route, ok := appRoute(m, routes)
		if !ok {
			continue
		}
		_, public, _ := appAddresses(m, routes)
		out = append(out, httpTarget("app:"+name, m.Title, upstreamURL(m, route),
			string(docker.ServedRoutes(routes, []docker.Route{route})[0].DisplayHost()), upstreamAccept))
		if public != "" {
			out = append(out, publicTarget(name, m.Title, public))
		}
	}
	return out, nil
}

func httpTarget(key, name, url, host string, accept []string) monitor.Target {
	return monitor.Target{Key: key, Name: name, Type: "http", URL: url, Host: host, Accept: accept}
}

func publicTarget(app, title, url string) monitor.Target {
	return httpTarget("public:"+app, title+" (public address)", url, "", publicAccept)
}

// upstreamURL is the address the edge sends the app's requests to. It uses
// the container's name, not the service's: two apps can both have a service
// called "server", and only the container name is unique on the network.
func upstreamURL(m catalog.Manifest, r docker.Route) string {
	host := r.Target.Host
	for _, s := range m.Services {
		if s.Name == host {
			host = m.Name + "-" + s.Name
			break
		}
	}
	path := "/"
	if r.IsPath() && !r.StripPrefix {
		path = r.Path
	}
	return fmt.Sprintf("http://%s:%d%s", host, r.Target.Port, path)
}

// NewMonitoring builds the service over the installed apps and edge routes.
func NewMonitoring(st *store.Store, catalogDir string, host *hostHealth) *monitor.Service {
	installed := func(name string) (bool, error) { return catalog.Installed(st, name, stackDirFor(name)) }
	host.st, host.catalogDir, host.installed = st, catalogDir, installed
	return &monitor.Service{
		Store:     st,
		Run:       monitor.Exec,
		Now:       time.Now,
		Reports:   host.reports,
		Installed: func() (bool, error) { return installed(monitor.Package) },
		Desired: func() ([]monitor.Target, error) {
			entries, err := catalog.Load(catalogDir)
			if err != nil {
				return nil, fmt.Errorf("catalog unavailable: %w", err)
			}
			set, err := loadEdgeRoutes(st)
			if err != nil {
				return nil, err
			}
			targets, err := monitorTargets(entries, installed, set.Routes)
			if err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			measured, err := host.targets(ctx)
			return append(targets, measured...), err
		},
	}
}

// MountMonitoring registers the monitoring routes.
func (s *Server) MountMonitoring(st *store.Store, mon *monitor.Service) {
	writeStatus := func(w http.ResponseWriter) {
		status, err := mon.Status()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, status)
	}
	s.mux.HandleFunc("GET /api/v1/monitoring", func(w http.ResponseWriter, _ *http.Request) { writeStatus(w) })
	s.mux.HandleFunc("POST /api/v1/monitoring/plan", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		if !decodeResolverRequest(w, r, &req) || !requireEnabled(w, req.Enabled) {
			return
		}
		plan, err := mon.Plan(r.Context(), *req.Enabled)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, plan)
	})
	s.mux.HandleFunc("POST /api/v1/monitoring/apply", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Enabled *bool  `json:"enabled"`
			Digest  string `json:"digest"`
		}
		if !decodeResolverRequest(w, r, &req) || !requireEnabled(w, req.Enabled) {
			return
		}
		action := "monitoring.disable"
		if *req.Enabled {
			action = "monitoring.enable"
		}
		actor := operatorActor(r)
		err := mon.Apply(r.Context(), *req.Enabled, req.Digest, actor)
		switch {
		case errors.Is(err, monitor.ErrPlanChanged):
			http.Error(w, err.Error(), http.StatusConflict)
			return
		case errors.Is(err, monitor.ErrBlocked):
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		entry := audit.Entry{Actor: actor, Action: action, Outcome: audit.OutcomeOK}
		if err != nil {
			entry.Outcome, entry.Detail = audit.OutcomeError, err.Error()
		}
		if _, auditErr := audit.New(st).Record(entry); auditErr != nil && err == nil {
			err = auditErr
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeStatus(w)
	})
}

// monitoringDoctorCheck warns while monitoring is on but not working: the
// last run failed, or changes wait for a verified Kuma version.
func monitoringDoctorCheck(mon *monitor.Service) func() []doctor.Check {
	return func() []doctor.Check {
		status, err := mon.Status()
		if err != nil || (!status.Enabled && status.Error == "") {
			return nil
		}
		var problems []string
		if status.Error != "" {
			problems = append(problems, status.Error)
		}
		if len(status.Pending) > 0 {
			problems = append(problems, fmt.Sprintf("Uptime Kuma %s has not been checked with Homestead, so %d monitor change(s) wait for a Homestead update. Existing monitors keep working.",
				status.KumaVersion, len(status.Pending)))
		}
		if len(problems) == 0 {
			return []doctor.Check{{Name: "monitoring", Status: doctor.StatusOK, Detail: fmt.Sprintf("Homestead reads %d monitor(s) in Uptime Kuma.", len(status.Monitors))}}
		}
		return []doctor.Check{{Name: "monitoring", Status: doctor.StatusWarn, Detail: strings.Join(problems, " ")}}
	}
}

// appRoute is the route an app's own web address uses.
func appRoute(m catalog.Manifest, all []docker.Route) (docker.Route, bool) {
	if routes := appsso.AppRoutes(m, all); len(routes) > 0 {
		return routes[0], true
	}
	return routeFor(m.Name, all)
}
