---
name: git
description: Commit, push, branch and open pull requests the careful way. Use whenever the user asks to commit, push, make a branch, open or update a pull request, tag, release, or put changes on GitHub.
---

# Git: commits, pushes and pull requests

Work from what git tells you, never from memory or a guess: run each step and read its output before the next. Do what the user asked and no more: "commit" is not "push", and "push" is not "open a pull request".

## Before anything

- `git status` and `git branch --show-current`: what changed, on which branch, and whether anything is staged already.
- `git remote -v` before a push: where it goes.
- The user's own rules come first: KYRO.md, their instructions, a CONTRIBUTING file.

## Committing

1. Read the whole change: `git diff` and `git diff --staged`.
2. Leave out what must not be committed: secrets (.env, keys, tokens, credentials), logs, build output, dependency folders, editor files, large binaries. Check .gitignore. Say what you left out and why. If a secret is staged, unstage it and tell the user.
3. Stage by name: `git add <files>`. Use `git add -A` only when every file in `git status` belongs in the commit.
4. One commit, one purpose. If the changes do unrelated things, ask the user whether to split them.
5. Write the message in the repository's style (`git log -n 10 --format=%s`): a first line of about 72 characters at most saying what changed and why it matters, a blank line, then the why if it is not obvious.
6. Commit with `git commit -m "…"`, or `-F <file>` for several lines. Never `--no-verify`: when a hook fails, fix what it found and commit again. Never `--amend` a commit that is already pushed. If `git config user.name` or `user.email` prints nothing, ask with ask_user and no options: "Git has no name and email set here. What name and email should this commit use?" If ask_user brings no answer (where no one can answer, as in a headless run, it tells you to choose yourself), do not choose: leave the commit undone and tell the user to set them (`git config user.name` and `git config user.email`), then ask for the commit again. Set exactly what the user types, for this repository only (`git config user.name "…"`, `git config user.email "…"`). Never look an author up in git log or offer one as a choice (that commits as someone else), never make one up, and never change the global settings.
7. Show it: `git log -1 --stat --format="%h %s"`.

## Pushing

- Only when the user asked. Check the branch and its upstream with `git status -sb`; the first push of a branch is `git push -u origin <branch>`.
- Push straight to main or master only when the user asked for it or the project works that way; when unsure, ask.
- Never force-push a shared branch. When the push is refused because the remote moved: `git pull --rebase` (or merge, as the project does), resolve, run the checks, push again. `--force-with-lease` only when the user asked, and only on their own branch.
- On a network error, try again a couple of times, then say what failed.

## Pull requests

- With the GitHub CLI: check `gh auth status`, push the branch, then `gh pr create --base <branch> --title "…" --body "…"`. Base it on the branch the user names, else the default branch.
- Title: what the change does. Body: what changed and why, how it was tested (the exact commands), and what a reviewer should look at. Follow the repository's template (.github/pull_request_template.md) when there is one.
- Show the pull request's address at the end.

## Conflicts and undoing

- Resolve a conflict by reading both sides; never take one side blindly. Run the checks afterwards.
- Undo safely: `git restore` for uncommitted changes the user wants gone, `git revert` for a pushed commit. Never `git reset --hard`, `git clean -fd` or `git checkout -- .` on uncommitted work without asking: it destroys work.

## Tags and releases

- Only when asked. Follow the project's version scheme (`git tag --list | tail`). Annotated tags: `git tag -a vX.Y.Z -m "…"`; a GitHub release with `gh release create`.

Done when what the user asked for exists and you have shown it: the hash and first line of the commit, the branch pushed, or the pull request's address.
