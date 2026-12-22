package main

import (
	"context"
	"fmt"
	"io"

	"homestead/internal/apiclient"
)

const ntfyUsage = "usage: homesteadctl ntfy [show] | ntfy iphone <on|off>"

// runNtfy shows where phones reach ntfy, and changes the iPhone signal (S572).
func runNtfy(ctx context.Context, client *apiclient.Client, args []string, stdout, stderr io.Writer) int {
	var view apiclient.Ntfy
	var err error
	switch {
	case len(args) == 0 || (len(args) == 1 && args[0] == "show"):
		view, err = client.Ntfy(ctx)
	case len(args) == 2 && args[0] == "iphone" && (args[1] == "on" || args[1] == "off"):
		view, err = client.SetNtfyIPhone(ctx, args[1] == "on")
	default:
		fmt.Fprintln(stderr, ntfyUsage)
		return exitUsage
	}
	if err != nil {
		return fail(stderr, err)
	}
	if !view.Ready {
		fmt.Fprintln(stdout, "ntfy is not installed; install it from the catalog")
	} else {
		where := "home network only; publish ntfy to get alerts away from home"
		if view.Public {
			where = "public"
		}
		fmt.Fprintf(stdout, "address   %s (%s)\n", view.Address, where)
	}
	signal := "off"
	if view.IPhone {
		signal = "on, through ntfy.sh"
	}
	fmt.Fprintf(stdout, "iPhone    %s\n", signal)
	return exitOK
}

// addNtfy turns alerts through ntfy on and prints the login, which is not
// shown again.
func addNtfy(ctx context.Context, client *apiclient.Client, stdout, stderr io.Writer) int {
	login, err := client.AddAlertNtfy(ctx)
	if err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "server    %s\nusername  %s\npassword  %s\ntopic     %s\n", login.Server, login.Username, login.Password, login.Topic)
	fmt.Fprintln(stdout, "enter these in the ntfy app; the password is not shown again. Then run: homesteadctl alerts test")
	return exitOK
}
