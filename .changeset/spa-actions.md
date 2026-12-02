---
"oh-my-webbridge": minor
---

# Interact with controls on single-page apps

Locators prefer visible controls when labels repeat. Use `wait` with `idle: true` to wait for DOM and network activity to settle, and `snapshot` with `compact: true` to reduce repeated accessibility text in Chrome. Checked-state actions support ARIA toggles, and `select_option` can choose an option from a combobox. ([#92](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/92))
