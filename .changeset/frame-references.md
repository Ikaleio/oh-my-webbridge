---
"oh-my-webbridge": patch
---

# Keep element references when switching frames

Return to a frame to reuse references from its snapshot while the document and element are still present. Chrome allows a child frame's execution context to become ready within the command deadline. ([#92](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/92))
