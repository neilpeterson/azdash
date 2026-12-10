# `text` panes

A `text` pane shows Markdown notes: a section header, runbook steps, on-call notes, links. It has no query, so it never fetches or shows a loading message. With no `height:`, a row of text panes is as tall as its content needs (at most half the pane area); when the content doesn't fit, select the pane and scroll it with `↑` `↓`, `pgup` `pgdn`, `g` `G` or the wheel (the bottom border shows `↓ N more`).

| Option | Meaning |
|---|---|
| `content` | Required. The Markdown to show (see below). |

| Markdown | Shows as |
|---|---|
| `#`, `##`, `###` | Headings: the theme's top color, the title color, dim; all bold |
| plain lines | Paragraphs, word-wrapped; lines next to each other join |
| `**bold**`, `*italic*` | Bright and bold; bright |
| `` `code` `` | On a darker background |
| `-`, `*`, `1.` | Lists with `•` (numbered ones keep their numbers); indent two spaces for one level of nesting |
| `>` | A quote, with a bar in the theme's color |
| `---` | A hairline across the pane |
| `[text](https://…)` | A link: the text in the theme's color, then the dim host, as in `edge runbook (wiki.example)`. Your terminal opens it on cmd- or ctrl-click (some need shift-click too; see [keys](../keys.md)). termetry never opens URLs itself. Only `https:` links are links; any other scheme shows as written. |

Anything else (HTML, images, tables) shows as written. Headings and links follow the theme, so `t` recolors them.

```yaml
name: notes
panes:
  - title: on call
    type: text
    width: full
    options:
      content: "# Edge · production"
  - title: runbook
    type: text
    width: full
    options:
      content: |
        ## When 5xx climbs
        1. Check **requests by status** and the `apim requests` table.
        2. Compare *edge traffic*.
           - Purge the cache only if the hit ratio is falling.
        > Page the API team after 15 minutes of 5xx above 1%.

        ---
        Runbook: [edge runbook](https://wiki.example/runbooks/edge)
```
