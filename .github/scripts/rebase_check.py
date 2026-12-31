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
conflicts, when GitHub runs no check. Drafts are skipped.
GitHub runs the checks of a pull request from outside the project only after a maintainer approves
them: until then, the comment says so and shows the results of the checks that only read the pull
request as data (pre_approval.py), once for each commit and description, and the status Before
approval. It never runs code of the pull request: it only reads the GitHub API and files as data.
"""

import json
import os
import subprocess
import sys
import time

import pre_approval

LABEL = "needs-rebase"
LABEL_COLOR = "d93f0b"
LABEL_DESCRIPTION = "The pull request has to be rebased onto its base branch"
STATUS = "Rebase"
APPROVAL_STATUS = "Before approval"
MAX_WAITING = 20
MARKER = "<!-- uyuni-rebase-check -->"
# The open pull requests into a branch, and whether GitHub can merge them: GitHub times out
# computing it for more than about 30 at a time
PULL_REQUESTS = """
query($owner: String!, $name: String!, $base: String!, $endCursor: String) {
  repository(owner: $owner, name: $name) {
    pullRequests(states: OPEN, baseRefName: $base, first: 25, after: $endCursor) {
      pageInfo { hasNextPage endCursor }
      nodes {
        number isDraft headRefOid body mergeable mergeStateStatus
        labels(first: 100) { nodes { name } }
      }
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


def code(value):
    """Text as inline code: a message cannot add markdown, links or mentions"""
    return "`" + " ".join(str(value).replace("`", "'").split())[:300] + "`"


def comment_body(repo, pull, why, results):
    """The comment: why the pull request has to be rebased, or not anymore, and, while its checks
    wait for the approval of a maintainer, the results of the checks that only read it
    """
    base = pull["base"]["ref"]
    if results is None and not why:
        return (
            f"{MARKER}\n> [!NOTE]\n> **No rebase needed anymore:** this pull request has no"
            f" conflicts with {base} and is up to date with it. A human reviews it when all"
            " its checks pass.\n"
        )
    waiting = results is not None
    results = results or []
    failed = [(name, problems) for name, problems in results if problems]
    passed = [name for name, problems in results if problems == []]
    unchecked = [name for name, problems in results if problems is None]
    retry = any(name == "Linked issue" for name, _ in failed)
    lines = [MARKER]
    if waiting:
        lines.append(pre_approval.fingerprint(pull, retry))
    if why or failed:
        lines += [
            "> [!CAUTION]",
            "> **A human reviews this pull request only when it needs no rebase and all its"
            " checks pass.**",
        ]
    else:
        lines += [
            "> [!NOTE]",
            "> **The checks of this pull request wait for a maintainer.** GitHub runs the checks"
            " of a pull request from outside the project only after a maintainer approves them."
            " A human reviews it when they all pass and it needs no rebase.",
        ]
    if why:
        problem = "It has conflicts with" if why == "conflicts" else "It is behind"
        lines += [
            "",
            f"**{problem} {base}:** rebase it.",
            "",
            "```bash",
            f"git fetch https://github.com/{repo}.git {base}",
            "git rebase -S FETCH_HEAD  # on a conflict: fix the files, git add them, git rebase --continue",
            "git push --force-with-lease",
            "```",
        ]
    if results:
        pending = "The checks that build and run its code wait for the approval of a maintainer."
        if failed:
            total = len(failed) + len(passed)
            summary = f"❌ {len(failed)} of {total} checks failed. {pending}"
        else:
            summary = f"✅ The {len(passed)} checks that only read it passed. {pending}"
        commit = pull["head"]["sha"][:9]
        lines += ["", f"Commit {commit}: {summary}"]
        for name, problems in failed:
            lines += ["", f"**{name}**", ""]
            lines += [f"- {code(problem)}" for problem in problems[:10]]
            if len(problems) > 10:
                lines.append(f"- and {len(problems) - 10} more")
        if unchecked:
            lines += [
                "",
                "Not checked, see the log of the scan: " + ", ".join(unchecked),
            ]
        if passed:
            lines += [
                "",
                f"<details><summary>{len(passed)} checks passed</summary>",
                "",
            ]
            lines += [f"- {name}" for name in passed] + ["", "</details>"]
    return "\n".join(lines) + "\n"


def write_comment(repo, pull, why, results):
    """Create the comment when the pull request has to be rebased or its checks wait, then only
    edit it; return its address"""
    number = pull["number"]
    comments = api(f"repos/{repo}/issues/{number}/comments?per_page=100")
    existing = next((c for c in comments if MARKER in c["body"]), None)
    body = comment_body(repo, pull, why, results)
    if existing and existing["body"].strip() == body.strip():
        return existing["html_url"]
    if not existing and not why and results is None:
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


def set_status(repo, sha, context, wanted, cleared, url):
    """Set a commit status to wanted, as (state, description), when it is not already so; with
    None, a status that was set turns into a success with the description cleared"""
    statuses = api(f"repos/{repo}/commits/{sha}/statuses?per_page=100")
    latest = next((s for s in statuses if s["context"] == context), None)
    if wanted is None:
        if not latest or latest["description"] == cleared:
            return
        wanted = ("success", cleared)
    state, description = wanted
    if latest and (latest["state"], latest["description"]) == wanted:
        return
    if os.environ.get("DRY_RUN"):
        print(f"Would set the status {context} to {state}: {description}")
        return
    fields = ["-f", f"state={state}", "-f", f"context={context}"]
    fields += ["-f", f"description={description[:140]}"]
    if url:
        fields += ["-f", f"target_url={url}"]
    gh("api", f"repos/{repo}/statuses/{sha}", *fields)
    print(f"The status {context} is {state}: {description}")


def set_statuses(repo, pull, why, results, url):
    """The status Rebase, and Before approval while the checks wait for the approval"""
    sha, base = pull["head"]["sha"], pull["base"]["ref"]
    wanted = None
    if why:
        problem = "conflicts with" if why == "conflicts" else "behind"
        wanted = ("failure", f"Needed: {problem} {base}")
    set_status(repo, sha, STATUS, wanted, "Not needed anymore", url)
    wanted = None
    ran = [name for name, problems in results or [] if problems is not None]
    if ran:
        failed = [name for name, problems in results if problems]
        state = "failure" if failed else "success"
        what = (
            f"{len(failed)} of {len(ran)} checks failed"
            if failed
            else f"{len(ran)} checks passed"
        )
        wanted = (state, f"{what}; the others wait for the approval")
    set_status(repo, sha, APPROVAL_STATUS, wanted, "The checks run now", url)


def waits(repo, sha):
    """Whether the runs of the commit wait for the approval of a maintainer"""
    path = f"repos/{repo}/actions/runs?head_sha={sha}&status=action_required&per_page=1"
    return api(path)["total_count"] > 0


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
    results = None
    if waits(repo, pull["head"]["sha"]):
        results = pre_approval.run_checks(repo, pull)
    print(
        f"Pull request {number}: "
        + (f"{why}, it has to be rebased" if why else "no rebase needed")
        + ("; its checks wait for the approval" if results is not None else "")
    )
    url = write_comment(repo, pull, why, results)
    set_label(repo, pull, bool(why))
    set_statuses(repo, pull, why, results, url)


def checked(repo, node):
    """Whether the comment has the results of the checks before the approval for the head commit
    and the description of the pull request"""
    number = node["number"]
    comments = api(f"repos/{repo}/issues/{number}/comments?per_page=100")
    found = next((c for c in comments if MARKER in c["body"]), None)
    pull = {"body": node["body"], "head": {"sha": node["headRefOid"]}}
    return bool(found) and pre_approval.unchanged(found["body"], pull)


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
    waiting = set()
    try:
        waiting = pre_approval.waiting_head_shas(repo)
    except subprocess.CalledProcessError as error:
        print("GitHub did not list the runs that wait: " + error.stderr[:200])
    budget = MAX_WAITING
    for pull in pulls:
        needed = (
            pull["mergeable"] == "CONFLICTING" or pull["mergeStateStatus"] == "BEHIND"
        )
        labelled = any(item["name"] == LABEL for item in pull["labels"]["nodes"])
        if pull["mergeable"] != "UNKNOWN" and needed != labelled:
            check(repo, pull["number"])
        elif pull["headRefOid"] in waiting and budget and not checked(repo, pull):
            budget -= 1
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
