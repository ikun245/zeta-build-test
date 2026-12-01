package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"zeta/server/builds"
)

func run(args []string, token string, out io.Writer) error {
	flags := flag.NewFlagSet("check-token", flag.ContinueOnError)
	flags.SetOutput(out)
	owner := flags.String("owner", "", "GitHub repository owner")
	repo := flags.String("repo", "", "GitHub repository name")
	dispatch := flags.Bool("dispatch", false, "actually run a workflow to verify Actions write access")
	workflow := flags.String("workflow", "", "workflow file name (required with -dispatch)")
	ref := flags.String("ref", "", "workflow branch or tag (required with -dispatch)")
	appID := flags.String("app-id", "", "workflow app_id input (required with -dispatch)")
	appName := flags.String("app-name", "", "workflow app_name input (required with -dispatch)")
	appURL := flags.String("app-url", "", "workflow app_url input (required with -dispatch)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if *dispatch && (*workflow == "" || *ref == "" || *appID == "" || *appName == "" || *appURL == "") {
		return errors.New("-dispatch requires -workflow, -ref, -app-id, -app-name and -app-url")
	}
	if !*dispatch && (*workflow != "" || *ref != "" || *appID != "" || *appName != "" || *appURL != "") {
		return errors.New("workflow inputs require -dispatch")
	}
	if token == "" {
		return errors.New("GITHUB_TOKEN is required")
	}
	client, err := builds.NewGitHub(*owner, *repo, token)
	if err != nil {
		return err
	}
	ctx := context.Background()
	access, err := client.CheckAccess(ctx)
	if err != nil {
		return err
	}
	visibility := "public"
	if access.Private {
		visibility = "private"
	}
	fmt.Fprintf(out, "Authenticated as: %s\nRepository: %s/%s (%s)\nActions runs: accessible", access.Login, *owner, *repo, visibility)
	if !access.Private {
		fmt.Fprint(out, " (public access does not prove an Actions permission grant)")
	}
	fmt.Fprintln(out)
	if !*dispatch {
		fmt.Fprintln(out, "Actions write: not verified (no workflow was triggered)")
		return nil
	}
	id, err := client.Dispatch(ctx, *workflow, *ref, builds.BuildInputs{
		AppID: *appID, AppName: *appName, AppURL: *appURL,
	})
	if err != nil {
		return fmt.Errorf("workflow dispatch failed; check GitHub before retrying because a run may have been created: %w", err)
	}
	fmt.Fprintf(out, "Actions write: dispatch accepted; run ID: %d\n", id)
	return nil
}

func main() {
	if err := run(os.Args[1:], os.Getenv("GITHUB_TOKEN"), os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}
