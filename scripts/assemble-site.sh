#!/bin/sh
# Build the GitHub Pages source from the README and agent skills.
set -eu

root=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
site=$root/site
repo=https://github.com/zloeber/contextport/blob/main
mkdir -p "$site/agents"

{
  printf '%s\n' '---' 'layout: default' 'title: ContextPort' '---' ''
  sed -E \
    -e "s#\\((docs/[^)]+)\\)#(${repo}/\\1)#g" \
    -e 's#\(\.agents/skills/([^)/]+)/SKILL\.md\)#(agents/\1)#g' \
    "$root/README.md"
} > "$site/index.md"

cp "$root/.agents/skills/use-contextport/SKILL.md" "$site/agents/use-contextport.md"
cp "$root/.agents/skills/operate-contextport/SKILL.md" "$site/agents/operate-contextport.md"
