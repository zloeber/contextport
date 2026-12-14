// Copyright 2025 soub4i.
// Adapted from https://github.com/soub4i/gh-relay (MIT) for ContextPort.

package github

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	githubAPIBase   = "https://api.github.com"
	maxResponseSize = 8 << 20
	maxBlobBytes    = 1 << 20
)

// Client reads repositories from the GitHub REST API.
type Client struct {
	token      string
	baseURL    string
	httpClient *http.Client
}

// NewClient returns a client that sends the token as a bearer credential.
func NewClient(token string) *Client {
	return &Client{
		token:   strings.TrimSpace(token),
		baseURL: githubAPIBase,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return errors.New("too many redirects")
				}
				if req.URL.Host != via[0].URL.Host {
					req.Header.Del("Authorization")
				}
				return nil
			},
		},
	}
}

// ValidateToken checks that the configured token can call the GitHub API.
func (c *Client) ValidateToken(ctx context.Context) error {
	if c.token == "" {
		return errors.New("GitHub token is not configured")
	}
	resp, err := c.get(ctx, "/user")
	if err != nil {
		return fmt.Errorf("token validation request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusUnauthorized {
		return errors.New("invalid GitHub token: unauthorized")
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("token validation failed with status: %d", resp.StatusCode)
	}
	return nil
}

// GetRepo fetches repository metadata.
func (c *Client) GetRepo(ctx context.Context, owner, repo string) (*RepoInfo, error) {
	resp, err := c.get(ctx, fmt.Sprintf("/repos/%s/%s", owner, repo))
	if err != nil {
		return nil, fmt.Errorf("fetching repo info: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("repository %s/%s not found or not accessible", owner, repo)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching repo info failed with status: %d", resp.StatusCode)
	}

	var info RepoInfo
	if err := decodeJSON(resp.Body, &info); err != nil {
		return nil, fmt.Errorf("decoding repo info: %w", err)
	}
	return &info, nil
}

// GetTree returns the recursive git tree for a branch or commit-ish.
func (c *Client) GetTree(ctx context.Context, owner, repo, ref string) (*Tree, error) {
	commitSHA, err := c.resolveRef(ctx, owner, repo, ref)
	if err != nil {
		return nil, err
	}

	resp, err := c.get(ctx, fmt.Sprintf("/repos/%s/%s/git/trees/%s?recursive=1", owner, repo, commitSHA))
	if err != nil {
		return nil, fmt.Errorf("fetching tree: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching tree failed with status: %d", resp.StatusCode)
	}

	var tree Tree
	if err := decodeJSON(resp.Body, &tree); err != nil {
		return nil, fmt.Errorf("decoding tree: %w", err)
	}
	return &tree, nil
}

// GetBlob downloads a git blob and returns its raw bytes.
func (c *Client) GetBlob(ctx context.Context, owner, repo, sha string) ([]byte, error) {
	resp, err := c.get(ctx, fmt.Sprintf("/repos/%s/%s/git/blobs/%s", owner, repo, sha))
	if err != nil {
		return nil, fmt.Errorf("fetching blob: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("blob %s not found", sha)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching blob failed with status: %d", resp.StatusCode)
	}

	var blob Blob
	if err := decodeJSON(resp.Body, &blob); err != nil {
		return nil, fmt.Errorf("decoding blob: %w", err)
	}
	if blob.Encoding != "base64" {
		return nil, fmt.Errorf("unexpected blob encoding: %s", blob.Encoding)
	}
	if blob.Size > maxBlobBytes {
		return nil, fmt.Errorf("blob %s is larger than %d bytes", sha, maxBlobBytes)
	}

	clean := strings.ReplaceAll(blob.Content, "\n", "")
	data, err := base64.StdEncoding.DecodeString(clean)
	if err != nil {
		return nil, fmt.Errorf("decoding blob content: %w", err)
	}
	if len(data) > maxBlobBytes {
		return nil, fmt.Errorf("blob %s is larger than %d bytes", sha, maxBlobBytes)
	}
	return data, nil
}

// GetCommits returns the latest commits on a branch.
func (c *Client) GetCommits(ctx context.Context, owner, repo, branch string) ([]CommitInfo, error) {
	resp, err := c.get(ctx, fmt.Sprintf("/repos/%s/%s/commits?sha=%s&per_page=20", owner, repo, branch))
	if err != nil {
		return nil, fmt.Errorf("fetching commits: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching commits failed with status: %d", resp.StatusCode)
	}

	var commits []CommitInfo
	if err := decodeJSON(resp.Body, &commits); err != nil {
		return nil, fmt.Errorf("decoding commits: %w", err)
	}
	return commits, nil
}

// ParseOwnerRepo splits "owner/repo" into its components.
func ParseOwnerRepo(ownerRepo string) (owner, repo string, err error) {
	parts := strings.SplitN(strings.TrimSpace(ownerRepo), "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.Contains(parts[1], "/") {
		return "", "", fmt.Errorf("invalid repository %q: expected owner/name", ownerRepo)
	}
	return parts[0], parts[1], nil
}

func (c *Client) resolveRef(ctx context.Context, owner, repo, ref string) (string, error) {
	resp, err := c.get(ctx, fmt.Sprintf("/repos/%s/%s/commits/%s", owner, repo, ref))
	if err != nil {
		return "", fmt.Errorf("resolving ref %q: %w", ref, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return "", fmt.Errorf("branch/ref %q not found in %s/%s", ref, owner, repo)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("resolving ref failed with status: %d", resp.StatusCode)
	}

	var commit struct {
		SHA string `json:"sha"`
	}
	if err := decodeJSON(resp.Body, &commit); err != nil {
		return "", fmt.Errorf("decoding ref response: %w", err)
	}
	if commit.SHA == "" {
		return "", fmt.Errorf("branch/ref %q did not resolve", ref)
	}
	return commit.SHA, nil
}

func (c *Client) get(ctx context.Context, path string) (*http.Response, error) {
	if c.token == "" {
		return nil, errors.New("GitHub token is not configured")
	}
	endpoint := strings.TrimRight(c.baseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "contextport")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func decodeJSON(r io.Reader, dest any) error {
	dec := json.NewDecoder(io.LimitReader(r, maxResponseSize))
	return dec.Decode(dest)
}
