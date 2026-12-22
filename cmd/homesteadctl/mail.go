package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"homestead/internal/apiclient"
)

const mailUsage = "usage: homesteadctl mail [show] | mail set --host NAME [--port 465] [--security tls|starttls] --username NAME --from ADDRESS [--password-file FILE | --password-stdin] | mail remove"

// runMail shows and changes the mail server that sends alerts (S571).
func runMail(ctx context.Context, client *apiclient.Client, args []string, stdout, stderr io.Writer) int {
	verb := "show"
	if len(args) > 0 {
		verb, args = args[0], args[1:]
	}
	var view apiclient.MailServer
	var err error
	switch {
	case verb == "show" && len(args) == 0:
		view, err = client.MailServer(ctx)
	case verb == "remove" && len(args) == 0:
		view, err = client.RemoveMailServer(ctx)
	case verb == "set":
		set := flag.NewFlagSet("mail set", flag.ContinueOnError)
		set.SetOutput(stderr)
		want := apiclient.MailServer{}
		set.StringVar(&want.Host, "host", "", "mail server name")
		set.IntVar(&want.Port, "port", 465, "mail server port")
		set.StringVar(&want.Security, "security", "", "tls or starttls (default: tls on port 465, else starttls)")
		set.StringVar(&want.Username, "username", "", "account name on the mail server")
		set.StringVar(&want.From, "from", "", "address the alerts are sent from")
		file := set.String("password-file", "", "file (mode 0600) holding the password")
		fromStdin := set.Bool("password-stdin", false, "read the password from standard input")
		if perr := set.Parse(args); perr != nil {
			return exitUsage
		}
		if set.NArg() > 0 || want.Host == "" || want.Username == "" || want.From == "" || (*file != "" && *fromStdin) {
			fmt.Fprintln(stderr, mailUsage)
			return exitUsage
		}
		if want.Security == "" {
			want.Security = "starttls"
			if want.Port == 465 {
				want.Security = "tls"
			}
		}
		password := ""
		if *file != "" || *fromStdin {
			if password, err = readPeoplePassword(*file, *fromStdin, stdin()); err != nil {
				return fail(stderr, err)
			}
		}
		view, err = client.SetMailServer(ctx, want, password)
	default:
		fmt.Fprintln(stderr, mailUsage)
		return exitUsage
	}
	if err != nil {
		return fail(stderr, err)
	}
	if !view.Configured {
		fmt.Fprintln(stdout, "no mail server; alerts are not sent by email")
		return exitOK
	}
	fmt.Fprintf(stdout, "server    %s port %d (%s)\naccount   %s\nfrom      %s\n", view.Host, view.Port, view.Security, view.Username, view.From)
	return exitOK
}
