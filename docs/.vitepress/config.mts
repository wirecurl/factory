import { defineConfig } from "vitepress"

// The documentation site. `npm run build` writes static HTML to
// .vitepress/dist, which any web server can host. The pages are plain
// Markdown with relative links, so they also read well on GitHub.
export default defineConfig({
  // Where the site lives: "/" on a domain of its own, "/docs/" inside the
  // Factory app.
  base: process.env.DOCS_BASE || "/",
  // README.md is the table of contents for reading on GitHub.
  srcExclude: ["README.md"],
  title: "Factory",
  description: "Sandboxes for coding agents on your own Linux machines",
  lang: "en",
  cleanUrls: true,
  lastUpdated: false,
  themeConfig: {
    search: { provider: "local" },
    outline: { level: [2, 3] },
    nav: [
      { text: "Guide", link: "/guide/introduction" },
      { text: "Use", link: "/use/runs" },
      { text: "Operate", link: "/operate/install" },
      { text: "Reference", link: "/reference/cli" },
    ],
    sidebar: [
      {
        text: "Getting started",
        items: [
          { text: "Introduction", link: "/guide/introduction" },
          { text: "Quick start", link: "/guide/quickstart" },
          { text: "Concepts", link: "/guide/concepts" },
        ],
      },
      {
        text: "Using Factory",
        items: [
          { text: "Runs and conversations", link: "/use/runs" },
          { text: "Workspace: changes, files, preview", link: "/use/workspace" },
          { text: "Git and GitHub", link: "/use/git" },
          { text: "Agent profiles", link: "/use/profiles" },
          { text: "Skills and helpers", link: "/use/skills" },
          { text: "Roles and the advisor", link: "/use/roles" },
          { text: "Credentials", link: "/use/credentials" },
          { text: "Subscription limits", link: "/use/limits" },
          { text: "Network", link: "/use/network" },
          { text: "Integrations", link: "/use/integrations" },
        ],
      },
      {
        text: "Running Factory",
        items: [
          { text: "Installation", link: "/operate/install" },
          { text: "Hosts", link: "/operate/hosts" },
          { text: "Previews", link: "/operate/previews" },
          { text: "Domains and HTTPS", link: "/operate/domains" },
          { text: "Sign-in and access", link: "/operate/access" },
          { text: "Lifetimes and cleanup", link: "/operate/lifetimes" },
          { text: "Security model", link: "/operate/security" },
          { text: "Data, backups, upgrades", link: "/operate/data" },
          { text: "Troubleshooting", link: "/operate/troubleshooting" },
        ],
      },
      {
        text: "Reference",
        items: [
          { text: "Command line", link: "/reference/cli" },
          { text: "HTTP API", link: "/reference/api" },
          { text: "Events", link: "/reference/events" },
          { text: "Configuration and files", link: "/reference/configuration" },
          { text: "Starter set", link: "/reference/starter-set" },
          { text: "Architecture", link: "/reference/architecture" },
        ],
      },
    ],
  },
})
