// Package model holds the domain types and validation rules shared by the portal, gateway and store.
package model

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// Report publication states.
const (
	StateDraft      = "draft"
	StateCompleting = "completing"
	StateReady      = "ready"
	StateFailed     = "failed"
	StateExpired    = "expired"
	StateDeleting   = "deleting"
	StateDeleted    = "deleted"
)

// User roles.
const (
	RoleAdmin     = "admin"
	RoleDeveloper = "developer"
)

var (
	slugPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	reportPattern   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)
	usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
)

func ID() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func ValidID(s string) bool {
	return s != "api" && s != "assets" && s != "reports" && reportPattern.MatchString(s)
}

func ValidUsername(s string) bool { return usernamePattern.MatchString(s) }

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// SlugFrom derives a project slug from the repository name the Allure publisher sends ("app" for
// team/app, the folder name for local runs); "" means none fits.
// shortcut: different repositories can share a slug ("a/app" and "b/app"), map them explicitly if that ever collides.
func SlugFrom(repo string) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(repo), "-"), "-")
	if len(s) > 63 {
		s = strings.TrimRight(s[:63], "-")
	}
	return s
}

func ValidBranch(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && len(s) <= 255 && !strings.ContainsAny(s, "\x00\r\n")
}

func ValidateURL(s string) error {
	if s == "" {
		return nil
	}
	u, err := url.Parse(s)
	// url.Parse allows control characters after "#".
	if err != nil || len(s) > 2048 || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") ||
		strings.ContainsFunc(s, unicode.IsControl) {
		return errors.New("URLs must be absolute http(s) URLs without credentials")
	}
	return nil
}

type User struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"-"`
	Role         string `json:"role"`
	Enabled      bool   `json:"enabled"`
}

func (u User) IsAdmin() bool { return u.Role == RoleAdmin }

// CanManage reports whether u may change p: administrators manage everything, developers their own projects.
func (u User) CanManage(p Project) bool {
	return u.ID != "" && (u.IsAdmin() || u.ID == p.OwnerID)
}

type Project struct {
	Slug              string `json:"slug"`
	Name              string `json:"name"`
	RepositoryURL     string `json:"repositoryUrl"`
	BranchURLTemplate string `json:"branchUrlTemplate"`
	DefaultBranch     string `json:"defaultBranch"`
	OwnerID           string `json:"ownerId"`
	OwnerName         string `json:"ownerName"`
	Enabled           bool   `json:"enabled"`
	Deleting          bool   `json:"deleting"`
	// Anonymous marks an unclaimed project: created by a visitor or by the shared token, so its
	// details may be missing and nobody has reviewed its tokens. Adopting or saving it clears the mark.
	Anonymous bool  `json:"-"`
	CreatedAt int64 `json:"createdAt"`
	RunCount  int   `json:"runCount"`
}

func NewProject() Project { return Project{DefaultBranch: "main", Enabled: true} }

func (p Project) Validate() error {
	if !slugPattern.MatchString(p.Slug) {
		return errors.New("slug must contain 1–63 lowercase letters, digits or hyphens")
	}
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > 200 {
		return errors.New("name must contain 1–200 bytes")
	}
	if err := ValidateURL(p.RepositoryURL); err != nil {
		return err
	}
	if err := validateBranchURLTemplate(p.BranchURLTemplate); err != nil {
		return err
	}
	if !ValidBranch(p.DefaultBranch) {
		return errors.New("main branch must contain 1–255 bytes without surrounding whitespace or control characters")
	}
	return nil
}

type Summary struct {
	Status  string `json:"status,omitempty"`
	Passed  int    `json:"passed"`
	Failed  int    `json:"failed"`
	Broken  int    `json:"broken"`
	Skipped int    `json:"skipped"`
	Unknown int    `json:"unknown"`
	Total   int    `json:"total"`
}

func (s Summary) Outcome() string {
	switch {
	case s.Failed+s.Broken > 0 || s.Status == "failed" || s.Status == "broken":
		return "failures"
	case s.Total == 0:
		return "empty"
	case s.Unknown > 0:
		return "unknown"
	case s.Skipped == s.Total:
		return "skipped"
	default:
		return "passed"
	}
}

type Metadata struct {
	CommitSHA    string `json:"commitSha,omitempty"`
	BuildURL     string `json:"buildUrl,omitempty"`
	PRURL        string `json:"prUrl,omitempty"`
	PRNumber     string `json:"prNumber,omitempty"`
	TargetBranch string `json:"targetBranch,omitempty"`
}

type Run struct {
	Sequence         int64    `json:"sequence"`
	ID               string   `json:"id"`
	ProjectSlug      string   `json:"projectSlug"`
	Branch           string   `json:"branch"`
	Name             string   `json:"name"`
	State            string   `json:"state"`
	PublicationError string   `json:"publicationError,omitempty"`
	Summary          Summary  `json:"summary"`
	Metadata         Metadata `json:"metadata"`
	CreatedAt        int64    `json:"createdAt"`
	UpdatedAt        int64    `json:"updatedAt"`
}

type Token struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedAt  int64  `json:"createdAt"`
	LastUsedAt int64  `json:"lastUsedAt"`
}

type Session struct {
	User User
	CSRF string
}
