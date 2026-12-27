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
	Releases string // where to find a value for VERSION; empty if the steps name this portal's release
	Docs     string // this version's docs folder
	Systems  []ciSystem
}

// ciSystem is template data so the runner's expressions in Step are displayed literally.
type ciSystem struct {
	ID, Name    string
	Secret      string // the name to save the token under
	SecretPlace string // where to save it, continuing the sentence
	StepPlace   string // what Step is and where it goes, continuing "Add this"
	Step        string
	Example     string // the complete pipeline in docs/examples
	Selected    bool
}

var releaseVersion = regexp.MustCompile(`^v\d+\.\d+\.\d+(-rc\.\d+)?$`)

func newCIGuide(project model.Project, version string) ciGuide {
	guide := ciGuide{Docs: hubRepository + "/blob/" + version + "/docs/"}
	if !releaseVersion.MatchString(version) {
		// Source builds have no published action or image.
		guide = ciGuide{Docs: hubRepository + "/blob/main/docs/", Releases: hubRepository + "/releases"}
		version = "VERSION"
	}
	guide.Systems = []ciSystem{
		{
			ID: "github", Name: "GitHub",
			Secret:      "ALLURE_TOKEN",
			SecretPlace: "a repository secret under Settings → Secrets and variables → Actions",
			StepPlace:   "step after the tests in your workflow",
			// GitHub withholds repository secrets from Dependabot, so its runs cannot publish.
			Step: actionStep(strings.TrimPrefix(hubRepository, "https://github.com/")+"@"+version,
				"github.actor != 'dependabot[bot]' && github.event.sender.login != 'dependabot[bot]' && github.event.pull_request.user.login != 'dependabot[bot]' && "),
			Example: "github-actions.yaml",
		},
		{
			ID: "gitlab", Name: "GitLab",
			Secret: "ALLURE_TOKEN",
			SecretPlace: "a masked variable under Settings → CI/CD → Variables. To publish from every branch, " +
				`turn off "Protect variable"; everyone who can push can then read the token`,
			StepPlace: "job to your pipeline. The comments at the end are about your test job",
			Step: `allure:
  stage: .post
  image:
    name: ` + publisherImage + version + `
    entrypoint: [""]
  when: always
  script:
    - node /opt/allure-portal-hub/ci/publish.mjs allure-results

# In your test job, keep the results, also when tests fail:
#   artifacts:
#     when: always
#     paths: [allure-results]
# If your test job has rules, copy them to the allure job,
# but change any "when: on_success" to "when: always".`,
			Example: "gitlab-ci.yaml",
		},
		{
			ID: "gitea", Name: "Gitea / Forgejo",
			Secret:      "ALLURE_TOKEN",
			SecretPlace: "a repository secret under Settings → Actions → Secrets",
			StepPlace:   "step after the tests in your workflow",
			Step:        actionStep(hubRepository+"@"+version, ""),
			Example:     "gitea-actions.yaml",
		},
		{
			ID: "woodpecker", Name: "Woodpecker",
			Secret: "allure_token",
			SecretPlace: "a repository secret for push and pull request events. " +
				"Require approval for pull requests, so that strangers cannot use it",
			StepPlace: "step after the tests in your pipeline",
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

// actionStep runs this repository's composite action. It skips pull requests from forks, which get no token.
func actionStep(uses, condition string) string {
	return `- name: Publish Allure
  if: ${{ !cancelled() && ` + condition + `(github.event_name != 'pull_request' || github.event.pull_request.head.repo.full_name == github.repository) }}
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
