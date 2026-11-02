package portal

// Snippets are template data so the runner's expressions are displayed literally.
const giteaSetup = `- name: Publish Allure
  if: ${{ always() && (github.event_name != 'pull_request' || github.event.pull_request.head.repo.full_name == github.repository) }}
  uses: https://YOUR_FORGE/infra/allure-portal-hub@PINNED_COMMIT
  with:
    token: ${{ secrets.ALLURE_TOKEN }}
    comment-token: ${{ secrets.ALLURE_COMMENT_TOKEN }}
    results: allure-results`

const woodpeckerSetup = `- name: allure
  image: YOUR_REGISTRY/allure-portal-hub-ci:PINNED_VERSION
  environment:
    ALLURE_TOKEN:
      from_secret: allure_token
    ALLURE_COMMENT_TOKEN:
      from_secret: allure_comment_token
  when:
    - status: [success, failure]
      event: [push, pull_request]`

const gitlabSetup = `allure:
  stage: .post
  image:
    name: YOUR_REGISTRY/allure-portal-hub-ci:PINNED_VERSION
    entrypoint: [""]
  when: always
  script:
    - node /opt/allure-portal-hub/ci/publish.mjs allure-results`
