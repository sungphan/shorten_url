#!/usr/bin/env bash
set -euo pipefail

branch=$1
for repo in "$2" "$3"; do
  git -C "$repo" fetch --quiet origin "refs/heads/$branch:refs/remotes/origin/$branch"
  if [ "$(git -C "$repo" rev-parse HEAD)" != "$(git -C "$repo" rev-parse "refs/remotes/origin/$branch")" ]; then
    echo "Refusing to deploy: $repo is not at the current $branch commit." >&2
    exit 1
  fi
done
