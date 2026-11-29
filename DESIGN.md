# Design

The customer storefront and, later, the back office share one style so they read as one product.

- **Style:** Corporate Functional (family Clean and functional), chosen by the owner on 2026-11-29 after a look at how Traveloka, Tiket.com and Turo lay out car booking. Roots: Material Design and enterprise product systems [MAT]. The first build of this style on 2026-11-29 used two hues, a blue band and orange blocks, 24 accent-colored elements on the catalog, system fonts and single-layer shadows; it was rebuilt the same day against the updated ui-ux-rules (C-08 to C-11, T-05 to T-09, D-01, G-02, I-07).
- **Subject:** a car-rental partner's storefront. A customer picks dates, compares the cars that are free, books one, pays through Midtrans and manages the booking. Each partner runs its own deployment, so the brand name and the API address are configuration, not design.
- **Language:** English interface text. Money is shown in rupiah with Indonesian grouping (`Rp 350.000`), dates as `20 Dec 2026`, times in WIB because the business runs on WIB.
- **Theme:** light only, at the owner's request on 2026-11-29. This deviates from C-06; no dark values exist in the CSS.
- **Rule precedence:** the STD rules of the ui-ux-rules skill (contrast, target size, focus, reflow) win over any value here. Every value in code comes from this file (S-03); a new value is added here first, with its reason.

## What the research showed

Patterns that Traveloka, Tiket.com and Turo share, and that this design follows (observed on 2026-11-29; conventions, not tested laws [CONV]):

1. A search card comes first and holds only what decides availability: dates (one partner has one location, so no location field).
2. Results are rows with a large photo, a short spec line with icons, and the price as "per day" with one action. Tiket.com's one horizontal row per car is the easiest to compare.
3. Filters sit beside the results on a wide screen and collapse on a phone.
4. The price a customer pays for the whole rental is the number that matters, so it is shown beside the daily rate once dates are chosen.

What this design does not copy: their several brand colors, promo blocks and illustrations. One accent and real data carry the page (C-09, C-11, W-04).

## Tokens

### Type (T-01, T-05 to T-09)

- **Sans: Barlow**, weights 400 and 600, self-hosted from the `@fontsource/barlow` package (latin subset, `font-display: swap`). Reason (C-11, T-09): Barlow is a low-contrast, slightly rounded grotesque drawn from California road and street signage, which fits a product about driving and reads as sturdy and friendly rather than as the default stack. Fallback if the file does not load: `system-ui, "Segoe UI", Roboto, Arial, sans-serif`; the fallback was looked at with the font blocked.
- **Mono: the system mono stack** (`ui-monospace, "Cascadia Code", Menlo, Consolas, monospace`), used only for booking codes. Reason: a code is short and a second web font for one string costs more than it gives (R-03).
- **Scale, one ratio of 1.25 from 16px:** **14** (badge and tag text only, T-05), **16** body, helper and table text, **20** card titles and prices, **25** section headings, **31** page headings. Five sizes, no others.
- **Weights:** 400 and 600 (T-07). Line height 1.5 for text, 1.2 for headings (T-06). No all-caps, text is flush left and never justified (T-10). Text blocks are capped at 65ch on the paragraph (T-08).

### Spacing (V-03, V-08)

4, 8, 16, 24, 32, 48, 64 px. Gaps inside a group use 4 to 16, between groups 24 or more (V-04).

### Shape and elevation (the style overrides P-02 and P-03)

- **Radius:** 4px controls and tags, 8px cards, the search card and dialogs. Nested radius (D-02) is waived: the only shapes near a container corner are photos, which the card clips with `overflow: hidden`, and the 4px controls sit 16px or more from any corner.
- **Border:** 1px `--line` on inputs and chips (they identify a control, 3:1); 1px `--rule` (decorative) on cards, rows and the header.
- **Elevation, two levels, each two layers tinted with the ink color (D-01):** `shadow-1` resting (a card or row that can be opened, the search card) `0 1px 2px rgb(56 51 46 / 0.08), 0 2px 8px rgb(56 51 46 / 0.06)`; `shadow-2` raised (a card under the pointer, the sticky booking summary, a dialog) `0 1px 2px rgb(56 51 46 / 0.10), 0 8px 24px rgb(56 51 46 / 0.12)`. Light comes from above: x is 0 and y is positive. There is no third level; the dialog uses `shadow-2` and its scrim.
- **Motion:** a shadow or background change of at most 150 ms on state changes; none under `prefers-reduced-motion`. The only loop is the spinner inside a busy button, replaced by a static ring under reduced motion (I-06, A-06).

### Layout

Content width at most 1200px, page margins 16 (phone), 24 (tablet), 32 (desktop). Catalog: filters in a 280px column beside the results from 960px up; below that the filters collapse behind one button. Car page: gallery and facts on the left, the booking summary on the right, sticky from 1024px. Controls are at least 44x44px (A-02).

### Color (C-01 to C-11, P-01)

Warm neutrals, one accent, status colors. About 60% of a screen is `bg`, about 30% is `surface` (cards, rows, the search card, the filter panel), about 10% or less is the accent, and the accent is only the primary action (C-08, C-09). The neutrals are tinted toward the accent's orange (C-10). Measured contrast is the WCAG ratio of the color on `bg` / on `surface` (`.dev/contrast4.js`).

| Role | Value | Used for | On bg / on surface |
|---|---|---|---|
| `bg` | `#F6F3EF` | page | - |
| `surface` | `#FFFFFF` | cards, rows, inputs, dialogs | - |
| `text` | `#38332E` | body, headings, prices, links, the focus ring | 11.29 / 12.49 |
| `muted` | `#544C44` | secondary text | 7.61 / 8.42 |
| `line` | `#857B71` | input and chip borders | 3.75 / 4.14 |
| `rule` | `#E5DFD7` | card edges, row dividers (decorative) | - |
| `cta` | `#FF8A1F` | the one primary button per screen | - |
| `on-cta` | `#2B1500` | text on the primary button | 7.36 on cta |
| `cta-border` | `#B85500` | edge of the primary button | 4.38 / 4.84 |
| `ink` | `#38332E` | the promotion banner and the footer | - |
| `on-ink` | `#F6F3EF` | text on `ink` | 11.29 on ink |
| `success` | `#05603A` | confirmed, paid, completed | - |
| `warning` | `#7A4204` | waiting for payment | - |
| `danger` | `#9B2316` | errors, destructive confirmation | - |

Status badges are a 12% tint of their hue over `surface` with the full hue as text: success 6.33, warning 6.63, danger 6.47, neutral (`muted`) 6.38 (G-02). The accent's reason (C-11): amber-orange is the color of a turn signal and of a rental key tag, the one signal on a dashboard that means "act now", and the product has exactly one such action per screen. Links are `text` with an underline, and the current nav item is marked by weight and an underline, so the accent stays rare.

## Signature (M-06)

**One search card is both the question and the summary.** The catalog opens on a single search card (pickup and return date, one orange "Search cars"). After a search the headline reads the answer back (`20 Dec → 23 Dec`), a line under it states what was found (`5 cars from Rp 300.000 / day`, counted from the API), every row prices the whole rental next to the daily rate, and type chips with counts sit above the results. Reason: availability depends on the dates, so the dates are the one decision on that screen (U-01, U-03) [MAT]. Not logged for Corporate Functional before (M-09).

## Three details from the subject (M-07)

1. **The price is shown as the sum it is**: `3 days × Rp 350.000 + driver Rp 150.000 × 3 = Rp 1.500.000`. A rental price is days times a daily rate, and the API's half-open dates mean the return day is not charged; the interface says so.
2. **The hold has a clock**: an unpaid booking is held for a limited time, so the booking page says `Held for you until 14:32 WIB` and counts down. That is the booking's real deadline, not a marketing countdown (W-05).
3. **The booking code is a reference slip**: `RC-20261128-ABMLHR` in the mono family with the pickup and return dates beside it, the way a rental voucher is read out at a counter.

## Decisions with reasons (Z-01)

- One accent, used for the primary action only; selected chips, step numbers and the active nav item are neutral (dark `text` fill or underline) [C-09, CONV].
- The search "band" is no longer a colored block: the page tint and white cards carry the structure, and the promotion banner and footer are the only `ink` blocks [C-08, CONV].
- Spec icons (seats, transmission, fuel, type) are inline SVG in `currentColor`, each beside its text label and hidden from screen readers [M-04, A-04].
- A car without a photo shows a plain box with the words "No photo yet", never a stock illustration [M-05, W-04]. Photos keep a 4:3 ratio [R-02].
- Each result row has one visible action, "View car", styled as the secondary button; the only filled button on the catalog is "Search cars" [V-01, B-03, B-07].
- Status labels carry a tint, one icon and a state word (`Waiting for payment`, `Confirmed`, `Cancelled`) [G-01 to G-04, WCAG 1.4.1].
- A busy button keeps its width: the label stays in place (hidden), a spinner is centred, the button is disabled and `aria-busy` is set; one click sends one request [B-04, I-02].
- Focus is a 2px outline in the text color with a 2px offset on every focusable element; the orange is only 2.4:1 on the page, so the text color is used (B-05, WCAG 1.4.11).
- A disabled control is described by the text next to it (`aria-describedby`): the pager's "Previous page" points at "Page 1 of 3" [B-06].
- Lists and details load with a skeleton of the real layout; the status text stays in a live region for screen readers [I-07, A-05]. The skeleton is static, so there is no looping shimmer.
- Native `<dialog>` for confirmation so focus handling and Escape come from the platform [A-01, STD]. The dialog states the refund consequence before the confirm button [I-04, I-11].
- Native date inputs: the platform picker is keyboard accessible and localised; the API takes plain `YYYY-MM-DD` [A-05, CONV].
- Filters collapse behind a button on narrow screens with CSS only, so the server-rendered page and the first client render are identical [A-07, R-01].
- The catalog and car pages are server-rendered so search engines and link previews get real HTML; account screens are client-only [CONV, owner decision 2026-11-29].
- After a route change, focus moves to the page's `h1` and the title updates [A-01, STD].
- Native radio buttons keep the browser's round shape (the audit reports `50%`) [A-01, CONV].
- Access tokens live in memory and the single-use refresh token in `localStorage`: the API issues bearer tokens, not cookies. Mitigation: a strict `Content-Security-Policy` and no third-party scripts [CONV].

## Catalog content (M-08, W-04)

Everything on the catalog is either data from the API or a statement about how this system works. There are no promotions, ratings, "best seller" labels or free-cancellation badges, because the API has none.

- **Type chips** with a count per type (one API call per type with `per_page=1`, counted from `meta.total`, made on the server) filter in one click and keep the chosen dates. Types with no car are hidden unless selected [CONV].
- **"From" price and car count** come from the cheapest car in the same results. The highlight tile shows only the lowest daily rate, because "newest car" changes nothing the customer does next [U-04].
- **How it works** (three steps) and **Why book here** (four points) restate the rental rules: the price is days times the daily rate and the return day is free, the car is held while the customer pays (the length is a partner setting, so no number is printed), payment is online through Midtrans, and cancelling refunds according to the days left before pickup.

## Promotion banner (M-08, W-04)

The only promotional content is a banner the partner writes: the superadmin sets a headline, an optional text and an optional button in settings (`storefront.banner_*`), the API serves it at `GET /storefront`, and the catalog shows it above the search card. With no headline there is no banner. It is an `ink` block with `on-ink` text (11.29:1) and an outlined button, so it adds no accent. The link accepts a path on the site or an `https` address only. The design never invents the promotion text.

## Never

Gradients, decorative shapes, a third shadow level, pure black shadows, a second accent hue, a colored band behind the search, solid filled status pills, centered body text, justified text, stock illustrations, invented numbers, ratings, urgency, "free cancellation" badges or discounts the API does not provide, emoji as decoration.
