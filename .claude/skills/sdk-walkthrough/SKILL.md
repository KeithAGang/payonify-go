---
name: sdk-walkthrough
description: Walk me through one part of the SDK until I can explain it, then record my review.
disable-model-invocation: true
---

The goal is a person who can explain the code. You are the guide; their explanation is the evidence.

1. **Pick one row** of `docs/REVIEW.md`: the one they name, else the first marked "Nobody yet".
2. **Walk it** one function at a time, in the order a call runs. Show the real code, say what it does and which failure it prevents, then stop for questions. Done when every function in the row's files has been shown.
3. **Ask them to explain back**, without looking: what happens on the normal path, what happens when it fails halfway, and what would break if one line you pick were deleted. Run that deletion in a scratch copy to settle it.
4. **Simplify what they can't explain.** Code that stays unclear after two explanations is the finding: note it and fix it through `sdk-change`.
5. **Record it** only when they say they've read it all and their explanation was right: put their name, the date and the commit in the row, in their words.
