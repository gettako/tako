package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// githubAPI is the GitHub REST root. Tests point it at a local server.
var githubAPI = "https://api.github.com"

// Update states reported by the system version check.
const (
	updateUpToDate  = "up_to_date"
	updateAvailable = "available"
	updateUnknown   = "unknown"
)

// mainComparison is how a running commit relates to the newest nightly of main.
type mainComparison struct {
	Status        string // updateUpToDate, updateAvailable or updateUnknown
	LatestCommit  string // the newest nightly when it is ahead of the running commit
	CommitsBehind int
	URL           string
	Commits       []CommitSummary // the first commits main has that this build lacks, oldest first
}

// CommitSummary is one incoming commit as the update dialog shows it.
type CommitSummary struct {
	SHA   string `json:"sha"`
	Title string `json:"title"`
}

// compareWithMain asks GitHub how commit relates to main. Main being ahead of commit means an
// update is available; a commit that is not on GitHub (a local or unpushed build) or any request
// failure is unknown, never "up to date".
func compareWithMain(ctx context.Context, commit string) mainComparison {
	if commit == "" {
		return mainComparison{Status: updateUnknown}
	}
	head := nightlyHead(ctx)
	if head == "" {
		return mainComparison{Status: updateUnknown}
	}
	endpoint := fmt.Sprintf("%s/repos/gettako/tako/compare/%s...%s", githubAPI, url.PathEscape(commit), url.PathEscape(head))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return mainComparison{Status: updateUnknown}
	}
	req.Header.Set("User-Agent", "Tako-Platform-Updater")
	req.Header.Set("Accept", "application/vnd.github.v3+json")
	resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req)
	if err != nil {
		return mainComparison{Status: updateUnknown}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return mainComparison{Status: updateUnknown}
	}
	var body struct {
		Status  string `json:"status"`
		AheadBy int    `json:"ahead_by"`
		HTMLURL string `json:"html_url"`
		Commits []struct {
			SHA    string `json:"sha"`
			Commit struct {
				Message string `json:"message"`
			} `json:"commit"`
		} `json:"commits"`
	}
	if json.NewDecoder(resp.Body).Decode(&body) != nil {
		return mainComparison{Status: updateUnknown}
	}
	switch body.Status {
	case "ahead": // main has commits this build lacks
		out := mainComparison{Status: updateAvailable, CommitsBehind: body.AheadBy, URL: body.HTMLURL, LatestCommit: head}
		for _, c := range body.Commits {
			title, _, _ := strings.Cut(c.Commit.Message, "\n")
			out.Commits = append(out.Commits, CommitSummary{SHA: c.SHA, Title: strings.TrimSpace(title)})
		}
		return out
	case "identical", "behind": // up to date, or this build is ahead of main
		return mainComparison{Status: updateUpToDate, URL: body.HTMLURL}
	default: // diverged
		return mainComparison{Status: updateUnknown, URL: body.HTMLURL}
	}
}

var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// nightlyHead returns the newest commit of main that has images, or the head of main when GitHub
// does not name one, which the nodes then build. It is "" when GitHub cannot say either.
func nightlyHead(ctx context.Context) string {
	const runs = "/repos/gettako/tako/actions/workflows/nightly.yml/runs?branch=main&status=success&per_page=1"
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubAPI+runs, nil); err == nil {
		req.Header.Set("User-Agent", "Tako-Platform-Updater")
		if resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req); err == nil {
			defer resp.Body.Close()
			var body struct {
				Runs []struct {
					Commit string `json:"head_sha"`
				} `json:"workflow_runs"`
			}
			if json.NewDecoder(resp.Body).Decode(&body) == nil && len(body.Runs) > 0 && fullCommit.MatchString(body.Runs[0].Commit) {
				return body.Runs[0].Commit
			}
		}
	}
	return commitOf(ctx, "main")
}

// nightlyTarget returns what an update installs. A master that is newer than the newest images
// keeps its commit, because an older build cannot read a newer database.
func nightlyTarget(ctx context.Context, running string) string {
	if compareWithMain(ctx, running).Status == updateUpToDate {
		return running
	}
	return nightlyHead(ctx)
}

// commitOf returns the commit a branch or tag points at, or "" when GitHub cannot say.
func commitOf(ctx context.Context, ref string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubAPI+"/repos/gettako/tako/commits/"+url.PathEscape(ref), nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Tako-Platform-Updater")
	req.Header.Set("Accept", "application/vnd.github.sha")
	resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		return ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	return strings.TrimSpace(string(b))
}
