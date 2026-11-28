---
status: accepted
---

# The website is a Hugo project with the Hextra theme

Supersedes [0013](0013-the-website-is-a-self-contained-zensical-project.md) in its choice of generator. Its split still holds: the **website** is the self-contained project in `website/`, the **developer docs** in `docs/` are never published, and a user-facing page never goes in `docs/`.

The website is built with [Hugo](https://gohugo.io/) and the [Hextra](https://imfing.github.io/hextra/) theme. `website/hugo.yaml` is the config, English pages are in `website/content/`, their German twins at the same paths in `website/content-de/`, and images, fonts, brand files and scripts in `website/static/`. The site's own CSS is `website/assets/css/custom.css`, and its templates are in `website/layouts/`: the head additions, the favicons and the `tablet` shortcode.

Zensical builds one language per project. The German site was therefore a second project, `zensical.de.toml`, that borrowed the English site's styles and images by root-absolute paths. Serving it locally took two servers started in order, and only one of them showed the result. Hugo builds every language of one project in one run, with a language switch that knows each page's twin. Hextra brings what the old theme setup was assembled to do: a section sidebar under a top navbar, search, dark mode, a blog for News, and GitHub-style alerts, folding ones included.

## Considered Options

Staying on Zensical meant keeping the two-project German site and a young generator whose packaged release in nixpkgs had to be bumped by hand (`packages/zensical/`). Hugo is in nixpkgs and its single binary is all CI needs.

Hextra is installed as a Hugo module pinned in `website/go.mod`, as its documentation recommends, rather than as a git submodule or a vendored copy. Hugo fetches modules through Go, so the dev shell and the deploy workflow carry Go alongside Hugo. A theme upgrade is `hugo mod get github.com/imfing/hextra@<version>` and a reviewable change to `go.mod` and `go.sum`.

Pages use plain Markdown wherever Hextra or Hugo has a Markdown form, so they stay readable on GitHub. Admonitions are GitHub alerts (`> [!WARNING] Title`, `> [!NOTE]- Title` for one that starts folded), buttons are a paragraph of links with a `{.da-buttons}` block attribute, and links between pages are relative `.md` paths, which Hextra resolves to page addresses. Shortcodes are kept for what Markdown cannot say: tabs, icons, feature cards and the tablet mockup.

## Consequences

- Every public address is kept. Posts keep `/news/YYYY/MM/DD/<slug>/` through a permalink rule, categories keep `/news/category/<name>/`, and the redirect stubs (`redirect:` in front matter, rendered by `layouts/_partials/custom/head-end.html`) still answer at every old address. `/flash/seed/` must stay one, because devices show it. Heading anchors are kept too; where Hugo's slugs differ from Zensical's (`&`, `§`, umlauts), the old id is written on the heading, `## Überblick {#uberblick}`. The yearly archive pages (`/news/archive/2026/`) are gone.
- A page's title is its front matter `title`, not its first heading. Hextra prints it as the page's `h1`.
- A section needs an `_index.md`, which carries what applies to every page under it: `cascade: type: docs` gives About, Hardware and Legal Hextra's sidebar, and `cascade: type: blog` gives News posts their date and author line. A section that holds only redirect stubs (`flash/`, `usage/`) has `build: render: never`.
- `modules/core/kiosk.nix` takes the sponsor button artwork from `website/static/brand/`, so moving brand assets again breaks an image build, not just a page, as before.
- The build output is `website/public/` and Hugo's cache of processed assets `website/resources/`, both gitignored. `just website-serve` and `just website-build` remain the entry points; both `cd website`.
