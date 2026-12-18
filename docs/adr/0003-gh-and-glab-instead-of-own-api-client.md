# GitHub and GitLab through `gh` and `glab`

plandeck reads and writes issues by running `gh api graphql` and `glab api` instead of calling the APIs with its own client. Login, tokens, SSO and self-hosted GitLab are then the CLIs' concern, and plandeck stores no credentials; the cost is that the CLI must be installed and logged in, which plandeck reports as a problem when it is not. `serve` refreshes the issues every 30 s and when the browser tab gains focus, since webhooks cannot reach a server on `127.0.0.1`.
