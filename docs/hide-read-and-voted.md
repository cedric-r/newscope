# Hide Read, Hide Voted, Hide Visited and Mark Read Visited Modes

Newscope can hide articles that have already been read, voted on, or visited (clicked). The three `hide_*` filters are opt-in, independent, and only affect display — the articles stay in the SQLite database. `mark_read_visited` controls whether visiting an article also records it as read.

## Configuration

```yaml
server:
  hide_read: true        # hide articles after they are marked/recorded read
  hide_voted: true       # hide liked/disliked articles
  hide_visited: true     # hide articles after their title/Show Content is clicked
  mark_read_visited: true  # mark clicked/visited articles as read automatically
```

The three `hide_*` options default to `false`; `mark_read_visited` defaults to `true`. They can also be toggled at runtime in **Settings → Preferences → Article Visibility**; changes apply immediately and are persisted in the `settings` table (`hide_read` / `hide_voted` / `hide_visited` / `mark_read_visited`). A value saved there takes precedence over `config.yml`; when no saved value exists, the config file default is used. Editing `config.yml` alone still requires a restart.

| Option | Default | What it does |
| :-- | :-- | :-- |
| `server.hide_read` | `false` | Records read state, hides read articles from lists/search/RSS, and renders the Mark All Read button; the per-article Mark Read button is always shown |
| `server.hide_voted` | `false` | Hides articles with `like` or `dislike` feedback from lists/search/RSS |
| `server.hide_visited` | `false` | Records clicks on the article title link or **Show Content** in `items.visited_at` and hides visited articles from lists/search/RSS |
| `server.mark_read_visited` | `true` | Automatically marks visited/clicked articles as read; when `false`, visiting records only `visited_at` and leaves `read_at` unchanged |

## What counts as read

An article is marked read when:

- its **Mark Read** button is clicked;
- it is included in a **Mark All Read** action;
- its title link is opened or its in-app **Show Content** button is used **and** `server.mark_read_visited` is enabled (the default).

An article is marked **visited** separately when its title link is opened or its **Show Content** button is used. Clicking **Mark Read** or using **Mark All Read** records read state but does not mark the article visited. When `mark_read_visited` is enabled, the visit handler also calls `MarkItemRead` and sets `read_at`; when it is disabled, visiting records only `visited_at` and leaves `read_at` unchanged, so a visited article is not considered read.

The read state is stored in `items.read_at` as a UTC timestamp. Marking it unread again sets `read_at` to `NULL`. Read state is recorded even while `server.hide_read` is `false`; enabling the option later hides articles that were already opened. The classic RSS feed endpoints do not mark articles read — they only exclude articles read through the UI/API when the option is enabled.

## Settings UI

The **Settings → Preferences** tab includes an **Article Visibility** section with toggles for **Hide read articles**, **Hide voted articles**, **Hide visited articles** and **Mark visited articles as read**. Each toggle writes the persisted runtime setting through `POST /api/v1/settings/hide-read`, `POST /api/v1/settings/hide-voted`, `POST /api/v1/settings/hide-visited` or `POST /api/v1/settings/mark-read-visited` and refreshes the section via HTMX. When no value has been saved in the `settings` table, the effective value comes from `config.yml` (with `mark_read_visited` defaulting to `true`). The Configuration tab shows the effective values alongside the other config values.

## UI controls

### Mark Read

Each article card (expanded and condensed views) always includes a **Mark Read** button, regardless of `server.hide_read`. Clicking it calls `POST /api/v1/articles/{id}/read` through HTMX. When `server.hide_read` is enabled, the handler returns an empty `200` response so HTMX removes the card from the current list; when it is disabled the card stays in place and refreshes with a read marker. Clicking a title link or **Show Content** removes the card immediately when `hide_visited` is enabled, or when both `hide_read` and `mark_read_visited` are enabled (the visit marks the article read).

### Hide Visited and Mark Read Visited

When `server.hide_visited: true`, articles with a non-null `items.visited_at` are excluded from lists, search, dropdown counts and RSS, and clicking a title link or **Show Content** removes the card immediately. When it is disabled, clicking still records the visit but leaves the card visible. Read and visited state are independent: `hide_read` hides articles that were marked/recorded read, while `hide_visited` hides only articles that were actually opened. With `mark_read_visited` on (default), the visit also marks the article read; with it off, clicking an article sets only `visited_at` and leaves `read_at` unchanged, so `hide_read` alone keeps the clicked article visible.

### Mark All Read

When `server.hide_read: true`, a **Mark All Read** button is shown at the top of the main articles page next to **★ Liked** (not on search results pages). After a confirmation, it sends the current filters (`score`, `topic`, `feed`, `liked`) to `POST /api/v1/articles/read-all` and refreshes the list while keeping the current filter selections. It marks **all matching unread classified articles across all pages**, not just the articles visible on the current page.

When `server.hide_voted: true`, Mark All Read uses the same visibility rules as the article list: already voted articles are skipped unless the **★ Liked** filter is active.

### Voting

With `server.hide_voted: true`, clicking **Like** or **Dislike** on an article removes its card immediately (the HTMX feedback response is empty). The **★ Liked** filter overrides `hide_voted`, so liked articles can still be reviewed from that view. Note that `hide_read` still applies while reviewing liked articles.

## Filtering semantics

When enabled, the options apply to:

- article lists and pagination counts;
- full-text search results and counts;
- generated RSS feeds (`/rss`, `/rss/{topic}`).

`hide_read` excludes rows where `read_at IS NOT NULL`.

`hide_visited` excludes rows where `visited_at IS NOT NULL`.

`hide_voted` excludes rows where `user_feedback` is `'like'` or `'dislike'`, unless `ShowLikedOnly` (the **★ Liked** filter) is active.

## API

```bash
# mark one article read (200 empty for HTMX, 204 otherwise)
curl -X POST http://localhost:8080/api/v1/articles/42/read

# mark it unread again
curl -X DELETE http://localhost:8080/api/v1/articles/42/read

# mark visited (records that the article was clicked; when mark_read_visited is on, also marks it read)
curl -X POST http://localhost:8080/api/v1/articles/42/visit

# clear visited state
curl -X DELETE http://localhost:8080/api/v1/articles/42/visit

# runtime visibility settings (persisted in the settings table)
curl -X POST http://localhost:8080/api/v1/settings/hide-read
curl -X POST http://localhost:8080/api/v1/settings/hide-voted
curl -X POST http://localhost:8080/api/v1/settings/hide-visited
curl -X POST http://localhost:8080/api/v1/settings/mark-read-visited

# mark all unread articles matching filters as read
curl -X POST http://localhost:8080/api/v1/articles/read-all \
  -d 'score=7.0&topic=tech&feed=BBC&liked=on'
# -> {"marked": 12}
```

For `POST /api/v1/articles/read-all`, all filter fields are optional:

- `score` — minimum relevance score (float in `[0, 10]`, default `0`); malformed, negative, `NaN` or out-of-range values return `400`;
- `topic` — exact topic name;
- `feed` — feed title or derived host name;
- `liked` — `true`/`on` to only include liked articles.

## Database

`items` gains nullable `read_at DATETIME` and `visited_at DATETIME` columns with indexes `idx_items_read_at` and `idx_items_visited_at`. Existing databases are migrated automatically on startup in a single immediate schema transaction (`ALTER TABLE items ADD COLUMN ...`), so concurrent startups can safely run the migration. Vote state reuses the existing `items.user_feedback` / `feedback_at` columns. Read- or visited-state-only updates skip the FTS reindex and `updated_at` timestamp triggers.

Disabling an option (in Settings → Preferences or via `config.yml` + restart) exposes the stored items again; nothing is deleted. Normal cleanup rules still apply (low-score articles older than `schedule.cleanup_age` can be removed, while articles with user feedback are preserved).
