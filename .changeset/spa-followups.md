---
"oh-my-webbridge": patch
---

# Follow tab switches in batch idle waits and await combobox expansion

`batch` idle tracking now attaches to the active tab or frame across steps, `wait` with `idle` attaches its `MutationObserver` as soon as `documentElement` is ready, and Firefox `select_option` waits briefly for async ARIA combobox options after clicking.
