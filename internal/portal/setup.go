package portal

import (
	"regexp"
	"strings"

	"allure-portal-hub/internal/model"
)

const (
	hubRepository  = "https://github.com/jah118/allure-portal-hub"
	publisherImage = "ghcr.io/jah118/allure-portal-hub-ci:"
)

// ciGuide shows how to publish from each CI system with this portal's own release.
type ciGuide struct {
	Release string // empty for source builds, which have no published action or image
	Docs    string // link to this version's docs folder
	Systems []ciSystem
}

// ciSystem is template data so the runner's expressions in Step are displayed literally.
type ciSystem struct {
	ID, Name string
	Secret   string // what to save the token as
	Save     string // where to save it, continuing the sentence
	Add      string // what Step is and where it goes, continuing "Add this"
	Step     string
	Example  string // the complete pipeline in docs/examples
	Selected bool
}

var releaseVersion = regexp.MustCompile(`^v\d+\.\d+\.\d+(-rc\.\d+)?$`)

func newCIGuide(project model.Project, version string) ciGuide {
	guide := ciGuide{Release: version, Docs: hubRepository + "/blob/" + version + "/docs/"}
	if !releaseVersion.MatchString(version) {
		guide = ciGuide{Docs: hubRepository + "/blob/main/docs/"}
		version = "VERSION"
	}
	guide.Systems = []ciSystem{
		{
			ID: "github", Name: "GitHub",
			Secret:  "ALLURE_TOKEN",
			Save:    "a repository secret under Settings → Secrets and variables → Actions",
			Add:     "step after the tests in your workflow",
			Step:    actionStep(strings.TrimPrefix(hubRepository, "https://github.com/") + "@" + version),
			Example: "github-actions.yaml",
		},
		{
			ID: "gitlab", Name: "GitLab",
			Secret: "ALLURE_TOKEN",
			Save: "a masked variable under Settings → CI/CD → Variables. " +
				`Turn off "Protect variable" to publish from every branch`,
			Add: "job to your pipeline. Your test job must also keep its results, as the last lines show",
			Step: `allure:
  stage: .post
  image:
    name: ` + publisherImage + version + `
    entrypoint: [""]
  when: always
  script:
    - node /opt/allure-portal-hub/ci/publish.mjs allure-results

# In your test job:
#   artifacts:
#     when: always
#     paths: [allure-results]`,
			Example: "gitlab-ci.yaml",
		},
		{
			ID: "gitea", Name: "Gitea / Forgejo",
			Secret:  "ALLURE_TOKEN",
			Save:    "a repository secret under Settings → Actions → Secrets",
			Add:     "step after the tests in your workflow",
			Step:    actionStep(hubRepository + "@" + version),
			Example: "gitea-actions.yaml",
		},
		{
			ID: "woodpecker", Name: "Woodpecker",
			Secret: "allure_token",
			Save: "a repository secret for push and pull request events. " +
				"Require approval for pull requests, so that strangers cannot use it",
			Add: "step after the tests in your pipeline",
			Step: `- name: allure
  image: ` + publisherImage + version + `
  environment:
    ALLURE_TOKEN:
      from_secret: allure_token
  when:
    - status: [success, failure]
      event: [push, pull_request]`,
			Example: "woodpecker.yaml",
		},
	}
	selected := likelyCI(project)
	for i := range guide.Systems {
		guide.Systems[i].Selected = guide.Systems[i].ID == selected
	}
	return guide
}

// actionStep runs this repository's composite action, skipping pull requests from forks.
func actionStep(uses string) string {
	return `- name: Publish Allure
  if: ${{ always() && (github.event_name != 'pull_request' || github.event.pull_request.head.repo.full_name == github.repository) }}
  uses: ` + uses + `
  with:
    token: ${{ secrets.ALLURE_TOKEN }}
    results: allure-results`
}

// likelyCI guesses the CI from the project's branch links, which also know self-hosted forges.
func likelyCI(project model.Project) string {
	link := project.BranchURL("main")
	switch {
	case strings.Contains(link, "/-/tree/"):
		return "gitlab"
	case strings.Contains(link, "/src/branch/"):
		return "gitea"
	default:
		return "github"
	}
}
