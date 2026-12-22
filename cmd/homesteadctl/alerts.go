package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"homestead/internal/apiclient"
)

const alertsUsage = "usage: homesteadctl alerts [list] [--person WHO] | alerts <on|off> NAME [--person WHO] | alerts email [ADDRESS] | alerts ntfy | alerts test | alerts remove ID"

var alertWords = map[string]string{
	"up":          "is back up",
	"down":        "is down",
	"unreachable": "cannot be reached from outside the home",
	"attention":   "needs attention",
	"fine":        "is fine again",
}

// runAlerts shows and changes which alerts you, or a person, get (S568).
func runAlerts(ctx context.Context, client *apiclient.Client, args []string, stdout, stderr io.Writer) int {
	var who string
	var words []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--person" && i+1 < len(args) {
			who = args[i+1]
			i++
			continue
		}
		words = append(words, args[i])
	}
	list := len(words) == 0 || (len(words) == 1 && words[0] == "list")
	set := len(words) == 2 && (words[0] == "on" || words[0] == "off")
	test := len(words) == 1 && words[0] == "test" && who == ""
	email := len(words) > 0 && len(words) <= 2 && words[0] == "email" && who == ""
	var remove int64
	if len(words) == 2 && words[0] == "remove" && who == "" {
		remove, _ = strconv.ParseInt(words[1], 10, 64)
	}
	ntfy := len(words) == 1 && words[0] == "ntfy" && who == ""
	if !list && !set && !test && !email && !ntfy && remove <= 0 {
		fmt.Fprintln(stderr, alertsUsage)
		return exitUsage
	}
	if test {
		return testAlerts(ctx, client, stdout, stderr)
	}
	if ntfy {
		return addNtfy(ctx, client, stdout, stderr)
	}
	var person int64
	if who != "" {
		p, err := findPerson(ctx, client, who)
		if err != nil {
			return peopleFail(stderr, err)
		}
		person = p.ID
	}
	var view apiclient.AlertsView
	var err error
	switch {
	case set:
		view, err = client.SetAlert(ctx, person, words[1], words[0] == "on")
	case email:
		view, err = client.AddAlertEmail(ctx, strings.Join(words[1:], ""))
	case remove > 0:
		view, err = client.RemoveAlertDevice(ctx, remove)
	default:
		view, err = client.Alerts(ctx, person)
	}
	if err != nil {
		return fail(stderr, err)
	}
	if !view.Monitoring {
		fmt.Fprintln(stdout, "nothing is monitored; turn it on with: homesteadctl monitoring plan --on")
	}
	for _, c := range view.Choices {
		state := "off"
		if c.On {
			state = "on"
		}
		fmt.Fprintf(stdout, "%-4s%-20s %s\n", state, c.Subject, c.Title)
	}
	for _, e := range view.Recent {
		fmt.Fprintf(stdout, "%s %s %s\n", e.At.UTC().Format(time.RFC3339), e.Title, alertWords[e.State])
	}
	if len(view.Devices) == 0 {
		fmt.Fprintln(stdout, "nothing gets these alerts; turn them on in a browser under Alerts on the apps page, or with: homesteadctl alerts email, or alerts ntfy")
	}
	for _, d := range view.Devices {
		note := ""
		if d.FailedAt != nil {
			note = "  not delivered since " + d.FailedAt.UTC().Format(time.RFC3339)
		}
		kind := "browser"
		if d.Kind != "push" {
			kind = d.Kind
		}
		fmt.Fprintf(stdout, "%s %d  %s%s\n", kind, d.ID, d.Name, note)
	}
	return exitOK
}

func testAlerts(ctx context.Context, client *apiclient.Client, stdout, stderr io.Writer) int {
	results, err := client.TestAlerts(ctx)
	if err != nil {
		return fail(stderr, err)
	}
	code := exitOK
	for _, r := range results {
		if r.Error != "" {
			fmt.Fprintf(stdout, "%s: %s\n", r.Name, r.Error)
			code = exitError
			continue
		}
		fmt.Fprintf(stdout, "%s: sent\n", r.Name)
	}
	return code
}
