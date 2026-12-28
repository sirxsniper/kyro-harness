Skills read by internal/ext's tests, as other apps ship them.

- anthropic/pdf, anthropic/webapp-testing: github.com/anthropics/skills at
  719bc4d770751e89b8937629f83a2f87bcdef070 (skills/pdf, skills/webapp-testing), whole, with
  their LICENSE.txt (Apache License 2.0).
- anthropic/xlsx: the same commit's skills/xlsx/SKILL.md and LICENSE.txt only (its scripts
  folder, 1.3 MB of Office schemas, is left out). It holds the Excel references $B$2, $B$5
  and $B$6 that a loaded skill must keep as written.
- claude/command-development: Claude Code's plugin-dev plugin
  (anthropics/claude-plugins-official, plugins/plugin-dev/skills/command-development), its
  SKILL.md and the plugin's LICENSE (Apache License 2.0). It teaches $1 and $ARGUMENTS.
- pi/brave-search, pi/anti-slop-repo: made for these tests in pi's skill format (folded
  descriptions, {baseDir}, a package.json beside the skill). They are not pi's own files.
- dsh/release-notes (a folder) and dsh/review-checklist.md (a flat skill): made for these
  tests in DeepSeek Harness's format (whenToUse).

Line endings are LF, as the repository keeps every file.
