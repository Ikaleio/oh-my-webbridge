---
"oh-my-webbridge": patch
---

# Tighten skill reference guidance and warn on unknown action args

Update `SKILL.md` to direct callers to `references/` before guessing action names or JSON keys, and surface upfront warnings in extension results, errors, and `omw call` stderr when unrecognized keys are passed in `args`. ([#111](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/111))
