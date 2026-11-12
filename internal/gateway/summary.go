package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"log/slog"

	"allure-portal-hub/internal/model"
)

const (
	maxSummaryBytes = 4 << 20
	maxSummaryTests = 100000000
)

// allureSummary is the part of Allure's summary.json the catalog shows. Allure versions differ in
// where they put statistics and CI links, so both locations are read.
type allureSummary struct {
	Status    string        `json:"status"`
	CommitSHA string        `json:"commitSha"`
	BuildURL  string        `json:"ciRunHref"`
	PRURL     string        `json:"pullRequestHref"`
	Stats     model.Summary `json:"stats"`
	Statistic model.Summary `json:"statistic"`
	CI        struct {
		CommitSHA      string `json:"commitSha"`
		JobRunURL      string `json:"jobRunUrl"`
		PipelineRunURL string `json:"pipelineRunUrl"`
		TargetBranch   string `json:"targetBranch"`
		PullRequest    struct {
			ID  string `json:"id"`
			URL string `json:"url"`
		} `json:"pullRequest"`
	} `json:"ci"`
}

// readSummary records statistics and CI links from an uploaded summary.json. Invalid summaries are ignored.
func (g *Gateway) readSummary(ctx context.Context, id string, r io.Reader) {
	var s allureSummary
	if json.NewDecoder(r).Decode(&s) != nil {
		return
	}
	stats := s.Stats
	if stats.Total == 0 {
		stats = s.Statistic
	}
	stats.Status = s.Status
	if stats.Total < 0 || stats.Total > maxSummaryTests {
		return
	}
	// CI metadata the publisher already sent wins; the summary only fills what is missing.
	run, err := g.store.Run(ctx, id)
	if err != nil {
		slog.Error("record summary", "error", err)
		return
	}
	sent := run.Metadata
	m := model.Metadata{
		CommitSHA:    cmp.Or(sent.CommitSHA, s.CI.CommitSHA, s.CommitSHA),
		BuildURL:     cmp.Or(sent.BuildURL, s.CI.PipelineRunURL, s.BuildURL, s.CI.JobRunURL),
		PRURL:        cmp.Or(sent.PRURL, s.CI.PullRequest.URL, s.PRURL),
		PRNumber:     cmp.Or(sent.PRNumber, s.CI.PullRequest.ID),
		TargetBranch: cmp.Or(sent.TargetBranch, s.CI.TargetBranch),
	}
	if model.ValidateURL(m.BuildURL) != nil {
		m.BuildURL = ""
	}
	if model.ValidateURL(m.PRURL) != nil {
		m.PRURL = ""
	}
	if err := g.store.Summary(ctx, id, stats, m); err != nil {
		slog.Error("record summary", "error", err)
	}
}
