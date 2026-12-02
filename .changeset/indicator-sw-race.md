---
"oh-my-webbridge": patch
---

# Retry toolbar indicator updates across Chrome worker restarts

Retries global toolbar icon updates once when Chrome reports a transient `No SW` state during extension service worker startup or teardown, and logs persisting `No SW` teardown errors as warnings.
