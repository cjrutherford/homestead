package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"homestead/internal/apiclient"
)

const alertsUsage = "usage: homesteadctl alerts [list] [--person WHO] | alerts <on|off> NAME [--person WHO]"

var alertWords = map[string]string{
	"up":          "is back up",
	"down":        "is down",
	"unreachable": "cannot be reached from outside the home",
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
	if !list && !set {
		fmt.Fprintln(stderr, alertsUsage)
		return exitUsage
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
	if set {
		view, err = client.SetAlert(ctx, person, words[1], words[0] == "on")
	} else {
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
	return exitOK
}
