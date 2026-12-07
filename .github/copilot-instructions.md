# Copilot instructions

## Frontend build (`web/vuejs/dist`)

- Do not run `npm run build` (or any other command that writes to `web/vuejs/dist`) as part of a code change. The committed build always goes into its own separate commit, created only when explicitly requested.
- To check that the frontend compiles, use ESLint/Prettier and, if needed, a build into a temporary directory, e.g. `npx vite build --mode modern --outDir /tmp/nago-dist-check --emptyOutDir`.
- For browser tests, use the Vite dev server instead of rebuilding `dist`. It usually already runs locally on `http://localhost:8090` (start it with `npm run dev` in `web/vuejs` if not) and proxies `/api` and `/wire` to the Nago app on `localhost:3000`, so the app under test must run on port 3000.
