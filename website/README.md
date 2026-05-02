# Foundry Documentation Website

This directory contains the source for the [Foundry documentation site](https://foundry-ai.dev), built with [Docusaurus](https://docusaurus.io/).

## Prerequisites

- Node.js 18+
- npm

## Development

```bash
# Install dependencies
npm install

# Start local dev server (with hot-reload)
npm start
```

The dev server runs at `http://localhost:3000` by default. Most changes are reflected live without restarting.

## Build

```bash
npm run build
```

This generates static output in the `build/` directory that can be deployed to any static hosting provider.

## Project Structure

```
website/
├── docs/           # Markdown documentation pages
├── blog/           # Blog posts
├── src/            # Custom React components and CSS
├── static/         # Static assets (images, favicon)
├── docusaurus.config.ts  # Site configuration
└── sidebars.ts     # Sidebar navigation structure
```

## Adding Documentation

1. Create a `.md` or `.mdx` file under `docs/`.
2. Add frontmatter with at least `sidebar_position` to control ordering.
3. The sidebar updates automatically based on the file structure.

## Learn More

- [Docusaurus Documentation](https://docusaurus.io/docs)
- [Foundry Contributing Guide](../CONTRIBUTING.md)
