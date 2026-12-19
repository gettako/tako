package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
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

// mainComparison is how a running commit relates to the head of origin/main.
type mainComparison struct {
	Status        string // updateUpToDate, updateAvailable or updateUnknown
	LatestCommit  string // head of main when it is ahead of the running commit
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
	endpoint := fmt.Sprintf("%s/repos/gettako/tako/compare/%s...main", githubAPI, url.PathEscape(commit))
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
		out := mainComparison{Status: updateAvailable, CommitsBehind: body.AheadBy, URL: body.HTMLURL, LatestCommit: mainHead(ctx)}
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

// mainHead returns the commit at the head of main, or "" when GitHub cannot say. The compare
// response lists commits oldest first and only one page of them, so its last entry is not the head.
func mainHead(ctx context.Context) string { return commitOf(ctx, "main") }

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
