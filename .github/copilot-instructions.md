# Copilot instructions

## Frontend build (`web/vuejs/dist`)

- Do not run `npm run build` (or any other command that writes to `web/vuejs/dist`) as part of a code change. The committed build always goes into its own separate commit, created only when explicitly requested.
- To check that the frontend compiles, use ESLint/Prettier and, if needed, a build into a temporary directory, e.g. `npx vite build --mode modern --outDir /tmp/nago-dist-check --emptyOutDir`.
- For browser tests, use the Vite dev server instead of rebuilding `dist`. It usually already runs locally on `http://localhost:8090` (start it with `npm run dev` in `web/vuejs` if not) and proxies `/api` and `/wire` to the Nago app on `localhost:3000`, so the app under test must run on port 3000.

## Copyright headers

- Every new source file (Go, TS, Vue, CSS, …) gets the license header used throughout the repo, with the current year, in the file type's comment syntax:

  ```
  Copyright (c) <current year> worldiety GmbH

  This file is part of the NAGO Low-Code Platform.
  Licensed under the terms specified in the LICENSE file.

  SPDX-License-Identifier: Custom-License
  ```

- When modifying an existing file, update the year in its header to the current year.
- Generated files and files without a header (e.g. JSON) are left as they are.
