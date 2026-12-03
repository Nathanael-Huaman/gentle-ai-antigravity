package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gentleman-programming/gentle-ai/v5/internal/design"
)

const designUsage = `Usage: gentle-ai design <subcommand> [flags]

Manage local design prototypes (design/<slug>/, design/system.md, comments.json) and serve the localhost canvas.

Subcommands:
  init      Scaffold a new design prototype <slug> [--title <text>] [--cwd <dir>] [--json]
  list      List design prototypes under design/ [--cwd <dir>] [--json]
  comments  Read comments for a prototype <slug> [--cwd <dir>] [--json]
  comment   Add a comment to a prototype <slug> --body <text> [--author <name>] [--selector <css>] [--cwd <dir>] [--json]
  serve     Serve the localhost-only design canvas [--port <n>] [--cwd <dir>]
`

// RunDesign dispatches `gentle-ai design <init|list|comments|comment|serve>`.
func RunDesign(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("missing design subcommand; run `gentle-ai design --help` for usage")
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, err := io.WriteString(stdout, designUsage)
		return err
	case "init":
		return runDesignInit(args[1:], stdout)
	case "list":
		return runDesignList(args[1:], stdout)
	case "comments":
		return runDesignComments(args[1:], stdout)
	case "comment":
		return runDesignComment(args[1:], stdout)
	case "serve":
		return runDesignServe(args[1:], stdout)
	default:
		return fmt.Errorf("unknown design subcommand %q; run `gentle-ai design --help` for usage", args[0])
	}
}

func resolveDesignCwd(cwd string) (string, error) {
	if trimmed := strings.TrimSpace(cwd); trimmed != "" {
		return trimmed, nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("resolve working directory for `gentle-ai design`: %w", err)
	}
	return dir, nil
}

func runDesignInit(args []string, stdout io.Writer) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("missing design slug; run `gentle-ai design init <slug>`")
	}
	slug := strings.TrimSpace(args[0])
	fs := flag.NewFlagSet("design init", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var title string
	var cwd string
	var asJSON bool
	fs.StringVar(&title, "title", "", "prototype display title")
	fs.StringVar(&cwd, "cwd", "", "target repository directory")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return fmt.Errorf("invalid `gentle-ai design init` flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments %v; run `gentle-ai design init <slug>`", fs.Args())
	}
	repoDir, err := resolveDesignCwd(cwd)
	if err != nil {
		return err
	}
	proto, err := design.Init(repoDir, slug, title)
	if err != nil {
		return fmt.Errorf("`gentle-ai design init`: %w", err)
	}
	if asJSON {
		return writeIndentedJSON(stdout, proto)
	}
	_, _ = fmt.Fprintf(stdout, "Initialized design prototype %q at %s\n", proto.Slug, proto.Dir)
	return nil
}

func runDesignList(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("design list", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var cwd string
	var asJSON bool
	fs.StringVar(&cwd, "cwd", "", "target repository directory")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("invalid `gentle-ai design list` flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments %v; run `gentle-ai design list --json`", fs.Args())
	}
	repoDir, err := resolveDesignCwd(cwd)
	if err != nil {
		return err
	}
	items, err := design.List(repoDir)
	if err != nil {
		return fmt.Errorf("`gentle-ai design list`: %w", err)
	}
	if asJSON {
		return writeIndentedJSON(stdout, items)
	}
	if len(items) == 0 {
		_, _ = fmt.Fprintln(stdout, "No design prototypes found under design/")
		return nil
	}
	for _, item := range items {
		_, _ = fmt.Fprintf(stdout, "%-20s (%d comments) %s\n", item.Slug, item.CommentCount, item.IndexPath)
	}
	return nil
}

func runDesignComments(args []string, stdout io.Writer) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("missing design slug; run `gentle-ai design comments <slug>`")
	}
	slug := strings.TrimSpace(args[0])
	fs := flag.NewFlagSet("design comments", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var cwd string
	var asJSON bool
	fs.StringVar(&cwd, "cwd", "", "target repository directory")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return fmt.Errorf("invalid `gentle-ai design comments` flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments %v; run `gentle-ai design comments <slug>`", fs.Args())
	}
	repoDir, err := resolveDesignCwd(cwd)
	if err != nil {
		return err
	}
	comments, err := design.ReadComments(repoDir, slug)
	if err != nil {
		return fmt.Errorf("`gentle-ai design comments`: %w", err)
	}
	if asJSON {
		return writeIndentedJSON(stdout, comments)
	}
	if len(comments) == 0 {
		_, _ = fmt.Fprintf(stdout, "No comments for %q\n", slug)
		return nil
	}
	for _, c := range comments {
		_, _ = fmt.Fprintf(stdout, "[%s] %s (%s): %s\n", c.ID, c.Author, c.Selector, c.Body)
	}
	return nil
}

func runDesignComment(args []string, stdout io.Writer) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("missing design slug; run `gentle-ai design comment <slug> --body <text>`")
	}
	slug := strings.TrimSpace(args[0])
	fs := flag.NewFlagSet("design comment", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var body string
	var author string
	var selector string
	var cwd string
	var asJSON bool
	fs.StringVar(&body, "body", "", "comment text")
	fs.StringVar(&author, "author", "", "optional author")
	fs.StringVar(&selector, "selector", "", "optional CSS selector")
	fs.StringVar(&cwd, "cwd", "", "target repository directory")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return fmt.Errorf("invalid `gentle-ai design comment` flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments %v; run `gentle-ai design comment <slug> --body <text>`", fs.Args())
	}
	repoDir, err := resolveDesignCwd(cwd)
	if err != nil {
		return err
	}
	comment, err := design.AddComment(repoDir, slug, author, selector, body)
	if err != nil {
		return fmt.Errorf("`gentle-ai design comment`: %w", err)
	}
	if asJSON {
		return writeIndentedJSON(stdout, comment)
	}
	_, _ = fmt.Fprintf(stdout, "Added comment %s to %q\n", comment.ID, slug)
	return nil
}

func runDesignServe(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("design serve", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var port int
	var cwd string
	fs.IntVar(&port, "port", 4173, "localhost port to bind (0 for ephemeral)")
	fs.StringVar(&cwd, "cwd", "", "target repository directory")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("invalid `gentle-ai design serve` flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments %v; run `gentle-ai design serve --port 4173`", fs.Args())
	}
	if port < 0 || port > 65535 {
		return fmt.Errorf("invalid --port %d (must be 0..65535); run `gentle-ai design serve --port 4173`", port)
	}
	repoDir, err := resolveDesignCwd(cwd)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return fmt.Errorf("listen on localhost for `gentle-ai design serve`: %w", err)
	}
	srv := &http.Server{
		Handler:           design.NewHandler(repoDir),
		ReadHeaderTimeout: 10 * time.Second,
	}
	_, _ = fmt.Fprintf(stdout, "Serving gentle-design canvas at http://%s (repo: %s)\n", ln.Addr().String(), repoDir)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	go func() {
		<-sigCh
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	err = srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
