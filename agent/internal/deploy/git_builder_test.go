package deploy

import "testing"

func TestNormalizeRepoURL(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "empty", raw: "   ", want: ""},
		{name: "bare owner/repo", raw: "gettako/tako", want: "https://github.com/gettako/tako.git"},
		{name: "bare owner/repo with .git", raw: "gettako/tako.git", want: "https://github.com/gettako/tako.git"},
		{name: "bare with whitespace and trailing slash", raw: "  gettako/tako/  ", want: "https://github.com/gettako/tako.git"},
		{name: "github.com shorthand", raw: "github.com/gettako/tako", want: "https://github.com/gettako/tako.git"},
		{name: "github.com shorthand with .git", raw: "github.com/gettako/tako.git", want: "https://github.com/gettako/tako.git"},
		{name: "gitlab.com shorthand", raw: "gitlab.com/group/repo", want: "https://gitlab.com/group/repo.git"},
		{name: "gitlab.com nested group", raw: "gitlab.com/org/sub/repo", want: "https://gitlab.com/org/sub/repo.git"},
		{name: "bitbucket.org shorthand", raw: "bitbucket.org/team/app", want: "https://bitbucket.org/team/app.git"},
		{name: "custom self-hosted git host", raw: "git.internal.example.com/team/service", want: "https://git.internal.example.com/team/service.git"},
		{name: "full https preserved", raw: "https://github.com/gettako/tako", want: "https://github.com/gettako/tako"},
		{name: "full https with .git preserved", raw: "https://github.com/gettako/tako.git", want: "https://github.com/gettako/tako.git"},
		{name: "full http preserved", raw: "http://git.local/team/app.git", want: "http://git.local/team/app.git"},
		{name: "ssh scheme preserved", raw: "ssh://git@github.com/gettako/tako.git", want: "ssh://git@github.com/gettako/tako.git"},
		{name: "scp git@ preserved", raw: "git@github.com:gettako/tako.git", want: "git@github.com:gettako/tako.git"},
		{name: "local absolute path untouched", raw: "/tmp/local-git-repo-123", want: "/tmp/local-git-repo-123"},
		{name: "local relative dot path untouched", raw: "./my-repo", want: "./my-repo"},
		{name: "local parent relative path untouched", raw: "../other/repo", want: "../other/repo"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeRepoURL(tc.raw); got != tc.want {
				t.Errorf("normalizeRepoURL(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}
