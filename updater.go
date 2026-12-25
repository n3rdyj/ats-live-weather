package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	AppVersion             = "v2.8.11"
	GitHubRepoOwner        = "n3rdyj"
	GitHubRepoName         = "ats-live-weather"
	GitHubLatestReleaseAPI = "https://api.github.com/repos/" + GitHubRepoOwner + "/" + GitHubRepoName + "/releases/latest"
	GitHubReleasesPageURL  = "https://github.com/" + GitHubRepoOwner + "/" + GitHubRepoName + "/releases/latest"
)

// UpdateInfo describes the latest GitHub Release check result.
type UpdateInfo struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	Available      bool   `json:"available"`
	Title          string `json:"title"`
	Notes          string `json:"notes"`
	DownloadURL    string `json:"downloadUrl"`
	CheckedAt      string `json:"checkedAt"`
	Error          string `json:"error,omitempty"`
}

func parseVersionParts(tag string) []int {
	s := strings.TrimSpace(tag)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if idx := strings.IndexAny(s, "-+"); idx != -1 {
		s = s[:idx]
	}
	if s == "" {
		return nil
	}
	raw := strings.Split(s, ".")
	parts := make([]int, 0, len(raw))
	for _, p := range raw {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return nil
		}
		parts = append(parts, n)
	}
	return parts
}

// IsVersionNewer returns true if latestTag represents a strictly newer version than currentTag.
func IsVersionNewer(currentTag, latestTag string) bool {
	cur := parseVersionParts(currentTag)
	lat := parseVersionParts(latestTag)
	if len(cur) == 0 || len(lat) == 0 {
		return false
	}
	maxLen := len(cur)
	if len(lat) > maxLen {
		maxLen = len(lat)
	}
	for i := 0; i < maxLen; i++ {
		c, l := 0, 0
		if i < len(cur) {
			c = cur[i]
		}
		if i < len(lat) {
			l = lat[i]
		}
		if l > c {
			return true
		}
		if l < c {
			return false
		}
	}
	return false
}

// CleanReleaseNotes strips heavy Markdown syntax and trims long bodies for clean display.
func CleanReleaseNotes(body string, maxChars int) string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var cleaned []string
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" {
			if len(cleaned) > 0 && cleaned[len(cleaned)-1] != "" {
				cleaned = append(cleaned, "")
			}
			continue
		}
		// Strip common Markdown header/bold formatting cleanly
		t = strings.TrimLeft(t, "# ")
		t = strings.ReplaceAll(t, "**", "")
		t = strings.ReplaceAll(t, "`", "")
		cleaned = append(cleaned, t)
	}
	out := strings.TrimSpace(strings.Join(cleaned, "\n"))
	if out == "" {
		return "New improvements and bug fixes are ready to download on GitHub."
	}
	if maxChars > 0 && len(out) > maxChars {
		out = strings.TrimSpace(out[:maxChars]) + "..."
	}
	return out
}

type githubReleasePayload struct {
	TagName string `json:"tag_name"`
	Name    string `json:"name"`
	Body    string `json:"body"`
	HTMLURL string `json:"html_url"`
	Draft   bool   `json:"draft"`
}

// ValidateGitHubReleaseURL ensures an upstream release URL strictly points to this repo over HTTPS.
func ValidateGitHubReleaseURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") {
		return GitHubReleasesPageURL
	}
	wantPrefix := "/" + GitHubRepoOwner + "/" + GitHubRepoName + "/"
	if !strings.HasPrefix(u.Path, wantPrefix) {
		return GitHubReleasesPageURL
	}
	return u.String()
}

// FetchLatestGitHubRelease queries GitHub's public releases/latest endpoint.
func FetchLatestGitHubRelease() UpdateInfo {
	info := UpdateInfo{
		CurrentVersion: AppVersion,
		DownloadURL:    GitHubReleasesPageURL,
		CheckedAt:      time.Now().Format("15:04:05"),
	}

	req, err := http.NewRequest("GET", GitHubLatestReleaseAPI, nil)
	if err != nil {
		info.Error = err.Error()
		return info
	}
	req.Header.Set("User-Agent", "ATS-Live-Weather/"+AppVersion)
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := httpClient.Do(req)
	if err != nil {
		info.Error = err.Error()
		return info
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		info.Error = "No published GitHub release found yet"
		return info
	}
	if resp.StatusCode != http.StatusOK {
		info.Error = fmt.Sprintf("GitHub API returned HTTP %d", resp.StatusCode)
		return info
	}

	var rel githubReleasePayload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&rel); err != nil {
		info.Error = err.Error()
		return info
	}
	if rel.Draft || rel.TagName == "" {
		return info
	}

	info.LatestVersion = rel.TagName
	info.Title = rel.Name
	if info.Title == "" {
		info.Title = "ATS Live Weather " + rel.TagName
	}
	info.Notes = CleanReleaseNotes(rel.Body, 800)
	if rel.HTMLURL != "" {
		info.DownloadURL = ValidateGitHubReleaseURL(rel.HTMLURL)
	}
	info.Available = IsVersionNewer(AppVersion, rel.TagName)
	return info
}
