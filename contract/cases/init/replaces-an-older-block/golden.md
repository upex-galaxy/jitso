# Project rules

Keep this line.

<!-- BEGIN JITSO block=2 added=1: managed by "jitso setup instructions"; edits inside this block are replaced -->
## JITSO

In a project that has `jitso/jitso.yaml`:

- Prefer starting worker sessions with `jitso launch`. The guard warns on other ways of starting an agent without blocking them.
- A launch takes a build. When no saved one fits (`jitso build list`), compose one just in time with `jitso build draft -`; `jitso arsenal` lists what it may name. Saving it with `jitso build save` is optional.
- Load the `jitso` skill before you launch.
<!-- END JITSO block=2 -->

## After the block

Keep this one too.
