---
"oh-my-webbridge": patch
---

# Take turns refreshing the agent skill on every platform

`omw install-skill --refresh DIRECTORY` waits while another refresh of the same directory runs, through the lock file `DIRECTORY/.oh-my-webbridge.lock` beside the Skill, the same way on macOS, Linux and Windows. Native archives add the license texts of `github.com/gofrs/flock` and `golang.org/x/sys`, which the daemon includes for this lock. ([#82](https://github.com/oh-my-webbridge/oh-my-webbridge/pull/82))
