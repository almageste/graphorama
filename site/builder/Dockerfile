# Node.js, to build the documentation site in a container. Only here to pin its version by digest, which
# Dependabot updates.
# docker run --rm -v "$PWD:/repo" -w /repo/site "$(docker build -q site/builder)" npm run build
FROM node:24-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f
