package main

import "testing"

func Test_stripPluginCommandTokens_where_dokku_injects_colon_command_expect_token_removed(t *testing.T) {
	got := stripPluginCommandTokens([]string{"set", "cf-auto-tunnel:set", "myapp", "private"})
	want := []string{"set", "myapp", "private"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func Test_stripPluginCommandTokens_where_no_colon_tokens_expect_argv_unchanged(t *testing.T) {
	args := []string{"internal-trigger", "post-create", "myapp"}
	got := stripPluginCommandTokens(args)
	if len(got) != len(args) {
		t.Fatalf("got %v", got)
	}
	for i := range args {
		if got[i] != args[i] {
			t.Fatalf("got %v", got)
		}
	}
}
