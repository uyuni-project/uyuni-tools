#!/bin/bash
# SPDX-FileCopyrightText: 2026 SUSE LLC
#
# SPDX-License-Identifier: Apache-2.0

# Ignore when running in worktrees
if test ! -d .git/hooks; then
  exit 0
fi

cat >.git/hooks/pre-commit <<'EOF'
#!/usr/bin/bash
ARGS=(hook-impl --config=.pre-commit-config.yaml --hook-type=pre-commit)

HERE="$(cd "$(dirname "$0")" && pwd)"
ARGS+=(--hook-dir "$HERE" -- "$@")

if command -v pre-commit > /dev/null; then
    exec pre-commit "${ARGS[@]}"
else
    echo '`pre-commit` not found.  Did you forget to activate your virtualenv?' 1>&2
    exit 1
fi
EOF


cat >.git/hooks/pre-push <<'EOF'
#!/usr/bin/bash
ARGS=(hook-impl --config=.pre-commit-config.yaml --hook-type=pre-push)

HERE="$(cd "$(dirname "$0")" && pwd)"
ARGS+=(--hook-dir "$HERE" -- "$@")

if command -v pre-commit > /dev/null; then
    exec pre-commit "${ARGS[@]}"
else
    echo '`pre-commit` not found.  Did you forget to activate your virtualenv?' 1>&2
    exit 1
fi
EOF

chmod +x .git/hooks/pre-commit .git/hooks/pre-push
