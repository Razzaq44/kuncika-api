# Design

The customer storefront and, later, the back office share one style so they read as one product.

- **Style:** Modern Minimal (family Clean and functional), chosen by the owner on 2026-11-28. Roots: International Typographic Style [SWISS].
- **Subject:** a car-rental partner's storefront. A customer picks dates, finds a car that is free, books it, pays through Midtrans and manages the booking. Each partner runs its own deployment, so the brand name and the API address are configuration, not design.
- **Language:** English interface text (client-visible text is English in this project). Money is shown in rupiah with Indonesian grouping (`Rp 350.000`), dates as `20 Dec 2026`, times in WIB because the business runs on WIB.
- **Rule precedence:** the STD rules of the ui-ux-rules skill (contrast, target size, focus, reflow) win over any value here. Every value in code comes from this file (S-03); a new value is added here first, with its reason.

## Tokens

### Type (T-01, T-02, T-03)

- Two families, both system stacks, so nothing blocks rendering on a third party (R-03):
  - Sans: `system-ui, -apple-system, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif`
  - Mono (booking codes, amounts in tables): `ui-monospace, "Cascadia Code", Menlo, Consolas, monospace`
- Scale in px, no other sizes: **16** body and labels, **20** lead and card titles, **24** section headings, **32** page headings, **48** large headings, **72** display (the signature only).
- Weights: 400 and 600. Line height 1.5 for text, 1.2 for headings and display. Reading lines are capped at 70ch.
- No all-caps. Text is flush left.

### Spacing (V-03)

4, 8, 16, 24, 32, 48, 64 px. Gaps inside a group use 4 to 16, between groups 32 or more (V-04).

### Shape (style overrides P-02 and P-03)

- Radius: **2px** small (tags, thumbnails), **4px** controls (inputs, buttons), **6px** containers (cards, dialogs).
- Border: **1px** hairline in `--line`, only on inputs, cards that need a boundary and table rows. The focus outline is **2px** (state, not decoration).
- Shadow: **none**. Hierarchy comes from space and type.
- Motion: a fade of at most 150 ms on state changes; none under `prefers-reduced-motion`. Nothing loops.

### Layout

12-column grid, content width at most 1200px, page margins 16 (phone), 32 (tablet), 64 (desktop). Cards are placed on the grid and never nested. Controls are at least 44x44px (A-02).

### Color (C-01 to C-06, P-01)

One neutral ramp, one accent, fixed semantic colors. Measured contrast (WCAG ratio) is of the text or line color on the page background (`bg`) and on `surface`.

| Role | Light | Dark | Used for | Light on bg / surface | Dark on bg / surface |
|---|---|---|---|---|---|
| `bg` | `#FAFAFB` | `#14171C` | page | - | - |
| `surface` | `#FFFFFF` | `#1B1F26` | cards, inputs, dialogs | - | - |
| `text` | `#2C3340` | `#DDE1E8` | body and headings | 12.17 / 12.69 | 13.69 / 12.60 |
| `muted` | `#4B5463` | `#B3BAC6` | secondary text | 7.33 / 7.64 | 9.20 / 8.47 |
| `line` | `#7A8494` | `#7C8697` | input borders, hairlines | 3.62 / 3.78 | 4.89 / 4.50 |
| `accent` | `#1B4DB1` | `#9DB9FF` | the primary action, links, focus ring | 7.34 / 7.66 | 9.25 / 8.51 |
| `on-accent` | `#FFFFFF` | `#0B1530` | text on an accent fill | 7.66 on accent | 9.29 on accent |
| `error` | `#9B2316` | `#FFA39B` | errors, destructive confirmations | 7.61 / 7.94 | 9.38 / 8.63 |
| `success` | `#05603A` | `#7FDBA9` | confirmed, paid | 7.35 / 7.66 | 10.78 / 9.92 |
| `warning` | `#7A4204` | `#F2C36B` | held, needs attention | 7.72 / 8.05 | 10.94 / 10.07 |

Semantic colors always come with words (C-02). The dark theme follows `prefers-color-scheme` from the same tokens (C-06). Ratios were computed from the hex values with the WCAG formula and are re-measured in the rendered page by the audit script.

## Signature (M-06)

**The rental dates are the oversized headline of the catalog.** The page title is the chosen range in the display size (`20 Dec → 23 Dec`, then `3 days` in the lead size), instead of a generic "Our cars". Reason: availability depends on the dates, so the dates are the one decision on that screen (U-01) and the Swiss option "an oversized page title on the grid" gets a job instead of being decoration [THEORY: hierarchy follows the decision]. Not logged for Modern Minimal before (M-09).

## Three details from the subject (M-07)

1. **The price is shown as the sum it is**: `3 days × Rp 350.000 + driver Rp 150.000 × 3 = Rp 1.500.000`. A rental price is days times a daily rate, and the API's half-open dates mean the return day is not charged; the interface says so.
2. **The hold has a clock**: an unpaid booking is held for a limited time, so the booking page says `Held for you until 14:32 WIB` and counts down. That is the booking's real constraint, not a marketing countdown.
3. **The booking code is a reference slip**: `RC-20261128-ABMLHR` in the mono family with the pickup and return dates beside it, the way a rental voucher is read out at a counter.

## Decisions with reasons (Z-01)

- System fonts, no web fonts: no third-party script blocks rendering and the grotesque look comes from the platform [R-03, CONV].
- A car without a photo shows a plain box with the words "No photo yet", never a stock illustration [M-05, W-04].
- Status labels are words first (`Held`, `Confirmed`, `Cancelled`) and use a semantic color only where the state differs from the others [M-03, C-02].
- Native `<dialog>` for confirmation (cancel booking) so focus handling and Escape come from the platform [A-01, STD].
- Native date inputs for the rental dates: the platform picker is keyboard accessible and localised; the API takes plain `YYYY-MM-DD` [A-05, CONV].
- The storefront is Next.js with server rendering for the two public, indexable screens (catalog and car), because renters find a partner through search and a client-only page gives crawlers and link previews an empty document. Back-office screens will stay client-only: they are behind a login and need no index [CONV, owner decision 2026-11-29].
- The dialog scrim is `rgb(0 0 0 / 0.5)` in both themes: it only has to separate the page from the dialog, and the text on the dialog sits on `surface`, so it does not enter any contrast pair [M-01, CONV].
- After a route change, focus moves to the page's `h1` and the title updates, so a keyboard or screen-reader user starts at the new page instead of at the old link [A-01, STD].
- Native radio buttons keep the browser's round shape (the audit reports `50%`); they are platform controls, not a design token [A-01, CONV].
- The display size 72 shows at wide widths and falls back to 48 on narrow screens so the date headline never overflows 320px [A-07, STD].
- Access tokens live in memory and the single-use refresh token in `localStorage`: the API issues bearer tokens, not cookies, so a reload keeps the session at the price of exposing the refresh token to script on the page. Mitigations: a strict `Content-Security-Policy` from the web server and no third-party scripts [CONV].

## Never

Gradients, decorative shapes, shadows, centered body text, a second accent, stock illustrations, invented numbers or reviews, emoji as decoration.
