package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"homestead/internal/apiclient"
	"homestead/internal/operation"
)

func runUpdates(ctx context.Context, client *apiclient.Client, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: homesteadctl updates <list|apply|platform|verify|apply-platform|rollback-platform|trust> [flags]")
		return exitUsage
	}
	switch args[0] {
	case "list":
		return runUpdatesList(ctx, client, args[1:], stdout, stderr)
	case "apply":
		return runUpdatesApply(ctx, client, args[1:], stdout, stderr)
	case "platform":
		return runUpdatesPlatform(ctx, client, args[1:], stdout, stderr)
	case "verify":
		return runUpdatesVerify(ctx, client, args[1:], stdout, stderr)
	case "apply-platform":
		return runUpdatesApplyPlatform(ctx, client, args[1:], stdout, stderr)
	case "rollback-platform":
		return runUpdatesRollbackPlatform(ctx, client, args[1:], stdout, stderr)
	case "trust":
		return runUpdatesTrust(ctx, client, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown updates subcommand %q\n", args[0])
		return exitUsage
	}
}

func runUpdatesList(ctx context.Context, client *apiclient.Client, args []string, stdout, stderr io.Writer) int {
	// --database-major <package> plans that package with the owner's opt-in
	// to registry database majors (S562).
	majorFor := ""
	for i := 0; i < len(args); i++ {
		if args[i] == "--database-major" && i+1 < len(args) {
			majorFor = args[i+1]
			i++
			continue
		}
		fmt.Fprintln(stderr, "usage: homesteadctl updates list [--database-major PACKAGE]")
		return exitUsage
	}
	rows, err := client.UpdatesListMajor(ctx, majorFor)
	if err != nil {
		return fail(stderr, err)
	}
	for _, row := range rows {
		if !row.Installed {
			fmt.Fprintf(stdout, "%s not installed\n", row.Package)
			continue
		}
		if row.Refused != "" {
			fmt.Fprintf(stdout, "%s update plan refused: %s\n", row.Package, row.Refused)
			continue
		}
		if len(row.Plan.Services) == 0 {
			fmt.Fprintf(stdout, "%s already current\n", row.Package)
			continue
		}
		fmt.Fprintf(stdout, "%s updates:\n", row.Package)
		for _, move := range row.Plan.Services {
			fmt.Fprintf(stdout, "  %s: %s -> %s (%s)\n", move.Service, move.Current, move.Target, move.Source)
			if move.Digest != "" {
				fmt.Fprintf(stdout, "    digest: %s\n", move.Digest)
			}
		}
		for _, warning := range row.Plan.Warnings {
			fmt.Fprintf(stdout, "  warning: %s\n", warning)
		}
		for _, up := range row.Plan.DatabaseUpgrades {
			if up.DataDir != "" {
				fmt.Fprintf(stdout, "  database upgrade %s: data %s (%d bytes), needs %d bytes free\n", up.Service, up.DataDir, up.DataBytes, up.NeededBytes)
			}
		}
		for _, offer := range row.Plan.DatabaseMajorsAvailable {
			fmt.Fprintf(stdout, "  database major available: %s %s -> %s (opt in: homesteadctl updates list --database-major %s, then apply --database-major)\n", offer.Service, offer.Current, offer.Offered, row.Package)
		}
		for _, gap := range row.Plan.Provenance {
			if gap.Discovered || gap.Local {
				continue
			}
			fmt.Fprintf(stdout, "  %s: no registry listing from %s (%s)\n", gap.Service, gap.Registry, gap.Reason)
		}
		for _, cu := range row.Craft {
			state := "will be verified and built locally on apply"
			if cu.Built {
				state = "already built locally (apply re-verifies and rebuilds)"
			}
			fmt.Fprintf(stdout, "  craft image %s: %s\n", cu.Tag, state)
			if cu.Verdict != nil {
				fmt.Fprintf(stdout, "    last verdict: %s %s\n", cu.Verdict.State, cu.Verdict.Detail)
			}
		}
		if row.Plan.Backup {
			fmt.Fprintf(stdout, "  backup required: %s\n", row.Plan.BackupWhy)
		}
	}
	return exitOK
}

func runUpdatesApply(ctx context.Context, client *apiclient.Client, args []string, stdout, stderr io.Writer) int {
	// Manual scan like the apps group: flags may trail the package.
	backup := false
	var passwordFile string
	follow := false
	databaseMajor := false
	var craftIn apiclient.CraftApply
	craftUsed := false
	var positional []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--craft-allow-older":
			craftIn.AllowOlder, craftUsed = true, true
		case (args[i] == "--craft-manifest" || args[i] == "--craft-signature" || args[i] == "--craft-artifact") && i+1 < len(args):
			path, err := filepath.Abs(args[i+1])
			if err != nil {
				return fail(stderr, err)
			}
			switch args[i] {
			case "--craft-manifest":
				craftIn.Manifest = path
			case "--craft-signature":
				craftIn.Signature = path
			default:
				craftIn.Artifact = path
			}
			craftUsed = true
			i++
		case args[i] == "--backup":
			backup = true
		case args[i] == "--db-password-file" && i+1 < len(args):
			passwordFile = args[i+1]
			i++
		case args[i] == "--follow":
			follow = true
		case args[i] == "--database-major":
			databaseMajor = true
		case strings.HasPrefix(args[i], "-"):
			fmt.Fprintf(stderr, "unknown flag %q\n", args[i])
			return exitUsage
		default:
			positional = append(positional, args[i])
		}
	}
	if len(positional) != 1 {
		fmt.Fprintln(stderr, "usage: homesteadctl updates apply <package> [--backup] [--db-password-file FILE] [--follow] [--database-major] [--craft-manifest FILE --craft-signature FILE] [--craft-artifact FILE] [--craft-allow-older]")
		return exitUsage
	}
	dbPassword := ""
	if passwordFile != "" {
		password, err := readSecretFile(passwordFile)
		if err != nil {
			return fail(stderr, err)
		}
		dbPassword = password
	}
	// Plan first, show the pinned targets, and send them so a tag that
	// moves before the apply is refused (ADR-068).
	rows, err := client.UpdatesListMajor(ctx, majorPackage(databaseMajor, positional[0]))
	if err != nil {
		return fail(stderr, err)
	}
	targets := map[string]string{}
	for _, row := range rows {
		if row.Package != positional[0] {
			continue
		}
		if row.Refused != "" {
			return fail(stderr, fmt.Errorf("update plan refused: %s", row.Refused))
		}
		for _, move := range row.Plan.Services {
			fmt.Fprintf(stdout, "  %s: %s -> %s\n", move.Service, move.Current, move.Target)
			targets[move.Service] = move.Target
		}
	}
	var id int64
	var detail string
	if craftUsed {
		id, detail, err = client.ApplyUpdateMajor(ctx, positional[0], backup, dbPassword, targets, &craftIn, databaseMajor)
	} else {
		id, detail, err = client.ApplyUpdateMajor(ctx, positional[0], backup, dbPassword, targets, nil, databaseMajor)
	}
	if err != nil {
		return fail(stderr, err)
	}
	if id == 0 {
		if detail == "" {
			detail = "already current"
		}
		fmt.Fprintf(stdout, "%s: %s\n", positional[0], detail)
		return exitOK
	}
	fmt.Fprintf(stdout, "operation: %d\n", id)
	if detail != "" {
		fmt.Fprintf(stdout, "note: %s\n", detail)
	}
	if !follow {
		return exitOK
	}
	var last operation.Operation
	if err := client.StreamOperation(ctx, id, func(op operation.Operation) {
		last = op
		fmt.Fprintf(stdout, "%s: %s\n", op.Status, stepSummary(op))
	}); err != nil {
		if ctx.Err() != nil {
			return exitOK
		}
		return fail(stderr, err)
	}
	switch last.Status {
	case operation.StatusSucceeded:
		return exitOK
	default:
		return exitError
	}
}

// majorPackage is the package to plan with the database-major opt-in, or
// "" when the owner did not opt in.
func majorPackage(optIn bool, pkg string) string {
	if optIn {
		return pkg
	}
	return ""
}
