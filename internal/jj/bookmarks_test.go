package jj

import (
	"reflect"
	"testing"
)

func TestArgs(t *testing.T) {
	for _, tt := range []struct{ got, want []string }{
		{Push("tag", "a*", "other"), []string{"git", "push", "--tag", "exact:a*", "--remote", "exact:other"}},
		{Tug("a*", "abc"), []string{"bookmark", "move", "--to", "abc", "--", "exact:a*"}},
		{TugBackwards("a*", "abc"), []string{"bookmark", "move", "--allow-backwards", "--to", "abc", "--", "exact:a*"}},
		{RenameBookmark("-old", "-new"), []string{"bookmark", "rename", "--", "-old", "-new"}},
		{AddRemote("-name", "-url"), []string{"git", "remote", "add", "--", "-name", "-url"}},
		{RenameRemote("-old", "-new"), []string{"git", "remote", "rename", "--", "-old", "-new"}},
		{SetRemoteURL("-name", "-url"), []string{"git", "remote", "set-url", "--", "-name", "-url"}},
		{RemoveRemote("-name"), []string{"git", "remote", "remove", "--", "-name"}},
	} {
		if !reflect.DeepEqual(tt.got, tt.want) {
			t.Errorf("got %q, want %q", tt.got, tt.want)
		}
	}
}

func TestDecodeRefsNewestFirst(t *testing.T) {
	rows, err := DecodeRefs(Result{Stdout: `{"name":"a-old","committedAt":"2026-01-01T09:00:00+02:00"}
{"name":"b-missing","conflict":true}
{"name":"c-new","committedAt":"2026-01-01T08:00:00Z"}
{"name":"d-tied","committedAt":"2026-01-01T08:00:00Z"}`})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, row := range rows {
		names = append(names, row.Name)
	}
	if want := []string{"c-new", "d-tied", "a-old", "b-missing"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("got %q, want %q", names, want)
	}
}

func TestRedaction(t *testing.T) {
	r := Runner{Root: "/synthetic/project"}
	got := r.Redact("\x1b[31m/synthetic/project/file https://demo:secret@example.invalid token=abc\x1b[0m")
	if got != "<repo>/file https://<redacted>@example.invalid token=<redacted>" {
		t.Fatal(got)
	}
}
