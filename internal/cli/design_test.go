package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/gentleman-programming/gentle-ai/v5/internal/design"
)

func TestRunDesignInitListCommentAndComments(t *testing.T) {
	repo := t.TempDir()

	// init
	var out bytes.Buffer
	if err := RunDesign([]string{"init", "hero-v1", "--title", "Hero V1", "--cwd", repo, "--json"}, &out); err != nil {
		t.Fatalf("RunDesign(init) error = %v", err)
	}
	var proto design.Prototype
	if err := json.Unmarshal(out.Bytes(), &proto); err != nil || proto.Slug != "hero-v1" {
		t.Fatalf("unexpected init output: %s, err=%v", out.String(), err)
	}

	// comment
	out.Reset()
	if err := RunDesign([]string{"comment", "hero-v1", "--body", "Tighten padding", "--author", "dev", "--selector", ".card", "--cwd", repo, "--json"}, &out); err != nil {
		t.Fatalf("RunDesign(comment) error = %v", err)
	}

	// comments
	out.Reset()
	if err := RunDesign([]string{"comments", "hero-v1", "--cwd", repo, "--json"}, &out); err != nil {
		t.Fatalf("RunDesign(comments) error = %v", err)
	}
	var comments []design.Comment
	if err := json.Unmarshal(out.Bytes(), &comments); err != nil || len(comments) != 1 || comments[0].Body != "Tighten padding" {
		t.Fatalf("unexpected comments output: %s, err=%v", out.String(), err)
	}

	// list
	out.Reset()
	if err := RunDesign([]string{"list", "--cwd", repo, "--json"}, &out); err != nil {
		t.Fatalf("RunDesign(list) error = %v", err)
	}
	var items []design.Prototype
	if err := json.Unmarshal(out.Bytes(), &items); err != nil || len(items) != 1 || items[0].CommentCount != 1 {
		t.Fatalf("unexpected list output: %s, err=%v", out.String(), err)
	}
}

func TestRunDesignValidationAndHelp(t *testing.T) {
	repo := t.TempDir()

	var helpOut bytes.Buffer
	if err := RunDesign([]string{"--help"}, &helpOut); err != nil {
		t.Fatalf("RunDesign(--help) error = %v", err)
	}
	if !strings.Contains(helpOut.String(), "gentle-ai design") {
		t.Fatalf("unexpected help output: %q", helpOut.String())
	}

	for _, args := range [][]string{
		{},
		{"unknown"},
		{"init"},
		{"init", "../escape", "--cwd", repo},
		{"comment", "missing", "--cwd", repo},
		{"comments"},
		{"serve", "--port", "-1", "--cwd", repo},
		{"serve", "--port", "70000", "--cwd", repo},
	} {
		var out bytes.Buffer
		if err := RunDesign(args, &out); err == nil {
			t.Fatalf("RunDesign(%v) = nil, want error", args)
		}
	}
}
