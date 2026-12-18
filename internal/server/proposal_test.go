package server

import (
	"strings"
	"testing"
)

func TestParseProposalReadsFiles(t *testing.T) {
	text := strings.Join([]string{
		"CONTEXTPORT-FILE README.md sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		"hello",
		"CONTEXTPORT-END",
		"CONTEXTPORT-FILE notes/new.txt create",
		"fresh",
		"CONTEXTPORT-END",
	}, "\n")
	files, err := parseProposal(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("files = %+v", files)
	}
	if files[0].Path != "README.md" || files[0].Operation != "replace" || files[0].Content != "hello\n" {
		t.Fatalf("first = %+v", files[0])
	}
	if files[1].Path != "notes/new.txt" || files[1].Operation != "create" || files[1].Content != "fresh\n" {
		t.Fatalf("second = %+v", files[1])
	}
	if _, err := parseProposal("hello\n"); err == nil {
		t.Fatal("plain text was accepted")
	}
}
