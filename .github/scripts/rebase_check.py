#!/usr/bin/python3

# SPDX-FileCopyrightText: 2026 SUSE LLC
#
# SPDX-License-Identifier: Apache-2.0

"""Flag the pull requests that have to be rebased before they can be merged.

Usage: rebase_check.py pr REPOSITORY HEAD_OWNER HEAD_BRANCH HEAD_SHA
       rebase_check.py scan REPOSITORY BASE

A pull request has to be rebased when it has conflicts with its base branch, or when it is
behind it and the branch rules require it to be up to date. It then gets the label
needs-rebase, a failed status Rebase and a comment with the commands, which is edited when it
does not have to be rebased anymore. "pr" checks the open pull request of a commit, when a
check of the commit finishes; "scan", after a push to the base branch or every hour, the open
pull requests into it whose label is not right anymore, which also covers a push with
conflicts, when GitHub runs no check. Drafts are skipped. It never runs code of the pull
request: it only reads the GitHub API.
"""

import json
import os
import subprocess
import sys
import time

LABEL = "needs-rebase"
LABEL_COLOR = "d93f0b"
LABEL_DESCRIPTION = "The pull request has to be rebased onto its base branch"
STATUS = "Rebase"
MARKER = "<!-- uyuni-rebase-check -->"
# The open pull requests into a branch, and whether GitHub can merge them: GitHub times out
# computing it for more than about 30 at a time
PULL_REQUESTS = """
query($owner: String!, $name: String!, $base: String!, $endCursor: String) {
  repository(owner: $owner, name: $name) {
    pullRequests(states: OPEN, baseRefName: $base, first: 25, after: $endCursor) {
      pageInfo { hasNextPage endCursor }
      nodes { number isDraft mergeable mergeStateStatus labels(first: 100) { nodes { name } } }
    }
  }
}
"""


def gh(*args):
    """Run the GitHub CLI and return its standard output"""
    result = subprocess.run(["gh", *args], check=True, capture_output=True, text=True)
    return result.stdout


def api(path, *args):
    """A JSON document of the GitHub API"""
    return json.loads(gh("api", path, *args))


def find_pull_request(repo, owner, branch, sha):
    """The number of the open pull request with this head: GitHub leaves the list of the run
    empty for forks"""
    pulls = api(f"repos/{repo}/pulls?head={owner}:{branch}&state=open&per_page=100")
    return next((pull["number"] for pull in pulls if pull["head"]["sha"] == sha), None)


def reason(repo, number):
    """Why the pull request has to be rebased (conflicts, behind or None, unknown while GitHub
    computes whether it can be merged), and the pull request"""
    for wait in (0, 3, 6, 12):
        time.sleep(wait)
        pull = api(f"repos/{repo}/pulls/{number}")
        if pull["mergeable"] is not None:
            break
    else:
        return "unknown", pull
    if not pull["mergeable"]:
        return "conflicts", pull
    if pull["mergeable_state"] == "behind":
        return "behind", pull
    return None, pull


def comment_body(repo, base, why):
    """The comment of a pull request that has to be rebased, or not anymore"""
    if not why:
        return (
            f"{MARKER}\n> [!NOTE]\n> **No rebase needed anymore:** this pull request has no"
            f" conflicts with {base} and is up to date with it. A human reviews it when all"
            " its checks pass.\n"
        )
    problem = "It has conflicts with" if why == "conflicts" else "It is behind"
    lines = [
        MARKER,
        "> [!CAUTION]",
        "> **A human reviews this pull request only when it needs no rebase and all its"
        " checks pass.**",
        "",
        f"**{problem} {base}:** rebase it.",
        "",
        "```bash",
        f"git fetch https://github.com/{repo}.git {base}",
        "git rebase -S FETCH_HEAD  # on a conflict: fix the files, git add them, git rebase --continue",
        "git push --force-with-lease",
        "```",
    ]
    return "\n".join(lines) + "\n"


def write_comment(repo, pull, why):
    """Create the comment when the pull request has to be rebased, then only edit it; return
    its address"""
    number = pull["number"]
    comments = api(f"repos/{repo}/issues/{number}/comments?per_page=100")
    existing = next((c for c in comments if MARKER in c["body"]), None)
    body = comment_body(repo, pull["base"]["ref"], why)
    if existing and existing["body"].strip() == body.strip():
        return existing["html_url"]
    if not existing and not why:
        return None
    if os.environ.get("DRY_RUN"):
        print(body)
        return None
    if existing:
        comment_id = existing["id"]
        path = f"repos/{repo}/issues/comments/{comment_id}"
        comment = api(path, "-X", "PATCH", "-f", f"body={body}")
        print(f"Edited the comment {comment_id}")
    else:
        comment = api(f"repos/{repo}/issues/{number}/comments", "-f", f"body={body}")
        print("Created the comment")
    return comment["html_url"]


def set_label(repo, pull, wanted):
    """Set or remove the label, when it is not already so"""
    if wanted == any(item["name"] == LABEL for item in pull["labels"]):
        return
    if os.environ.get("DRY_RUN"):
        action = "add" if wanted else "remove"
        print(f"Would {action} the label {LABEL}")
        return
    number = pull["number"]
    if wanted:
        known = subprocess.run(
            ["gh", "api", f"repos/{repo}/labels/{LABEL}"],
            capture_output=True,
            check=False,
        )
        if known.returncode != 0:
            gh(
                "api",
                f"repos/{repo}/labels",
                "-f",
                f"name={LABEL}",
                "-f",
                f"color={LABEL_COLOR}",
                "-f",
                f"description={LABEL_DESCRIPTION}",
            )
        gh("api", f"repos/{repo}/issues/{number}/labels", "-f", f"labels[]={LABEL}")
    else:
        gh("api", "-X", "DELETE", f"repos/{repo}/issues/{number}/labels/{LABEL}")
    print(f"The label {LABEL} is " + ("set" if wanted else "removed"))


def set_status(repo, sha, why, base, url):
    """A failed status Rebase on the commit when it has to be rebased, a successful one when it
    had failed and it does not have to anymore"""
    statuses = api(f"repos/{repo}/commits/{sha}/statuses?per_page=100")
    latest = next((s for s in statuses if s["context"] == STATUS), None)
    if why:
        problem = "conflicts with" if why == "conflicts" else "behind"
        state, description = "failure", f"Needed: {problem} {base}"
    elif latest and latest["state"] == "failure":
        state, description = "success", "Not needed anymore"
    else:
        return
    if latest and (latest["state"], latest["description"]) == (state, description):
        return
    if os.environ.get("DRY_RUN"):
        print(f"Would set the status {STATUS} to {state}: {description}")
        return
    fields = ["-f", f"state={state}", "-f", f"context={STATUS}"]
    fields += ["-f", f"description={description}"]
    if url:
        fields += ["-f", f"target_url={url}"]
    gh("api", f"repos/{repo}/statuses/{sha}", *fields)
    print(f"The status {STATUS} is {state}: {description}")


def check(repo, number):
    """Flag the pull request when it has to be rebased, and unflag it when not anymore"""
    why, pull = reason(repo, number)
    if pull["state"] != "open":
        return
    if pull["draft"]:
        set_label(repo, pull, False)
        print(f"Pull request {number} is a draft: skipped")
        return
    if why == "unknown":
        print(
            f"GitHub has not computed yet whether pull request {number} can be merged"
        )
        return
    print(
        f"Pull request {number}: "
        + (f"{why}, it has to be rebased" if why else "no rebase needed")
    )
    url = write_comment(repo, pull, why)
    set_label(repo, pull, bool(why))
    set_status(repo, pull["head"]["sha"], why, pull["base"]["ref"], url)


def scan(repo, base):
    """After a push to the base branch, or every hour: check the open pull requests into it
    whose label is not right anymore, once GitHub has computed again whether they can be merged
    """
    owner, name = repo.split("/")
    pulls = None
    for _ in range(4):
        time.sleep(30)
        try:
            output = gh(
                "api",
                "graphql",
                "--paginate",
                "-H",
                "GraphQL-Features: merge_info_preview",
                "-f",
                f"owner={owner}",
                "-f",
                f"name={name}",
                "-f",
                f"base={base}",
                "-f",
                f"query={PULL_REQUESTS}",
                "--jq",
                ".data.repository.pullRequests.nodes[] | tojson",
            )
        except subprocess.CalledProcessError as error:
            print("GitHub did not list the pull requests: " + error.stderr[:200])
            continue
        pulls = [json.loads(line) for line in output.splitlines() if line]
        pulls = [pull for pull in pulls if not pull["isDraft"]]
        unknown = [pull for pull in pulls if pull["mergeable"] == "UNKNOWN"]
        if not unknown:
            break
        print(f"GitHub computes whether {len(unknown)} pull requests can be merged")
    if pulls is None:
        sys.exit("GitHub did not list the pull requests")
    for pull in pulls:
        if pull["mergeable"] == "UNKNOWN":
            continue
        needed = (
            pull["mergeable"] == "CONFLICTING" or pull["mergeStateStatus"] == "BEHIND"
        )
        labelled = any(item["name"] == LABEL for item in pull["labels"]["nodes"])
        if needed != labelled:
            check(repo, pull["number"])
    print(f"Checked {len(pulls)} pull requests into {base}")


def main(argv):
    """Check the pull request of a commit, or the pull requests into a branch"""
    if argv[1:2] == ["pr"] and len(argv) == 6:
        number = find_pull_request(*argv[2:6])
        if number is None:
            print("No open pull request has this commit as its head")
        else:
            check(argv[2], number)
    elif argv[1:2] == ["scan"] and len(argv) == 4:
        scan(argv[2], argv[3])
    else:
        print(__doc__, file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
