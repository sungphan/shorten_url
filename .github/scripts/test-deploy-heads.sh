#!/usr/bin/env bash
set -euo pipefail
script_dir=$(cd "$(dirname "$0")" && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT
for name in api ui; do
  git init -q --bare "$test_dir/$name.git"
  git clone -q "$test_dir/$name.git" "$test_dir/$name"
  git -C "$test_dir/$name" config user.name test
  git -C "$test_dir/$name" config user.email test@example.com
  git -C "$test_dir/$name" checkout -qb develop
  git -C "$test_dir/$name" commit -q --allow-empty -m initial
  git -C "$test_dir/$name" push -q -u origin develop
done
bash "$script_dir/check-deploy-heads.sh" develop "$test_dir/api" "$test_dir/ui"
git -C "$test_dir/ui" commit -q --allow-empty -m newer
git -C "$test_dir/ui" push -q
git -C "$test_dir/ui" checkout -q --detach HEAD^
if bash "$script_dir/check-deploy-heads.sh" develop "$test_dir/api" "$test_dir/ui" 2>/dev/null; then
  echo "Outdated UI commit was accepted" >&2
  exit 1
fi
git -C "$test_dir/ui" checkout -q develop
git -C "$test_dir/api" commit -q --allow-empty -m newer
git -C "$test_dir/api" push -q
git -C "$test_dir/api" checkout -q --detach HEAD^
if bash "$script_dir/check-deploy-heads.sh" develop "$test_dir/api" "$test_dir/ui" 2>/dev/null; then
  echo "Outdated API commit was accepted" >&2
  exit 1
fi
