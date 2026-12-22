package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"homestead/internal/apiclient"
)

const monitoringUsage = "usage: homesteadctl monitoring [status] | monitoring <plan|apply> --on|--off [--digest D]"

// runMonitoring shows the monitors in Uptime Kuma and turns Homestead's
// automatic ones on or off (S567, ADR-071).
func runMonitoring(ctx context.Context, client *apiclient.Client, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] == "status" && len(args) == 1) {
		status, err := client.Monitoring(ctx)
		if err != nil {
			return fail(stderr, err)
		}
		printMonitoring(stdout, status)
		return exitOK
	}
	var enabled, set bool
	var digest string
	rest := args[1:]
	for i := 0; i < len(rest); i++ {
		switch {
		case rest[i] == "--on":
			enabled, set = true, true
		case rest[i] == "--off":
			enabled, set = false, true
		case rest[i] == "--digest" && i+1 < len(rest):
			digest = rest[i+1]
			i++
		default:
			fmt.Fprintf(stderr, "unknown argument %q\n", rest[i])
			return exitUsage
		}
	}
	switch {
	case args[0] == "plan" && set:
		plan, err := client.MonitoringPlan(ctx, enabled)
		if err != nil {
			return fail(stderr, err)
		}
		printMonitoringPlan(stdout, plan)
		return exitOK
	case args[0] == "apply" && set && digest != "":
		status, err := client.MonitoringApply(ctx, enabled, digest)
		if err != nil {
			return fail(stderr, err)
		}
		printMonitoring(stdout, status)
		return exitOK
	}
	fmt.Fprintln(stderr, monitoringUsage)
	return exitUsage
}

func printMonitoring(w io.Writer, s apiclient.MonitoringStatus) {
	state := "off"
	if s.Enabled {
		state = "on"
	}
	fmt.Fprintf(w, "automatic monitors: %s\n", state)
	if !s.Installed {
		fmt.Fprintln(w, "Uptime Kuma is not installed")
	}
	if s.SyncedAt != nil && s.Enabled {
		fmt.Fprintf(w, "last check: %s (Uptime Kuma %s)\n", s.SyncedAt.UTC().Format(time.RFC3339), s.KumaVersion)
	}
	if s.Error != "" {
		fmt.Fprintf(w, "problem: %s\n", s.Error)
	}
	for _, a := range s.Pending {
		fmt.Fprintf(w, "waiting: %s %s\n", a.Op, a.Name)
	}
	for _, m := range s.Monitors {
		owner := ""
		if !m.Managed {
			owner = " (yours)"
		}
		fmt.Fprintf(w, "%-11s %s%s since %s\n", m.Status, m.Name, owner, m.Since.UTC().Format(time.RFC3339))
		if m.Status == "down" && m.Message != "" {
			fmt.Fprintf(w, "            %s\n", m.Message)
		}
	}
}

func printMonitoringPlan(w io.Writer, p apiclient.MonitoringPlan) {
	for _, c := range p.Changes {
		fmt.Fprintf(w, "- %s\n", c)
	}
	urls := map[string]string{}
	for _, m := range p.Monitors {
		urls[m.Key] = m.URL
		if m.Type == "push" {
			urls[m.Key] = "(measured by Homestead)"
		}
	}
	for _, a := range p.Actions {
		fmt.Fprintf(w, "%s: %s %s\n", a.Op, a.Name, urls[a.Key])
	}
	if len(p.Actions) == 0 && len(p.Blockers) == 0 {
		fmt.Fprintln(w, "no monitor changes")
	}
	for _, warning := range p.Warnings {
		fmt.Fprintf(w, "warning: %s\n", warning)
	}
	for _, b := range p.Blockers {
		fmt.Fprintf(w, "blocked: %s\n", b)
	}
	fmt.Fprintf(w, "digest: %s\n", p.Digest)
	if len(p.Blockers) == 0 {
		fmt.Fprintf(w, "approve with: homesteadctl monitoring apply %s --digest %s\n", onOffFlag(p.Enabled), p.Digest)
	}
}
