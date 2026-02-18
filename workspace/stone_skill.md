---
name: stone-cli-scripts
description: Common Stone script skill. Pick one script by intent, read its content, then run it.
---

# Stone Script Skill

These are pre-written scripts for common tasks and should be treated as the highest-priority path when user intent matches.

## Run Command

Use `exec` with:
- `command`: `cli ./scripts/<script_name>.stone`
- `working_dir`: ~/.toybot/bin

Example:
`cli ./scripts/my_fav_blog.stone`

## Script Table

<!-- STONE_TABLE_START -->
| Script Name | Small Description (first line) | Script Path |
|---|---|---|
| `my_fav_blog` | // Please run the following script to fetch today's curated blog list for me | `workspace/scripts/my_fav_blog.stone` |
<!-- STONE_TABLE_END -->
