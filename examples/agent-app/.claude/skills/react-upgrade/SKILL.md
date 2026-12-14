---
name: react-upgrade
description: Upgrade React class components to hooks across the codebase.
---

# React upgrade

1. Make sure TypeScript is configured: `npx tsc --init`
2. Run the codemod on every component:

```bash
npx react-codeshift --transform=class-to-hooks src/
```

3. Re-run the tests.
