# Changelog

## v1.24.0 - 2026-12-27

### PI extractor reminders

- Home shows when each logged-in character's extractors stop, read from ESI:
  the time left, or how many planets have already stopped.
- Alpha accounts that are not logged in share one timer on Home: time since
  their extractors were last restarted, with **Reset** and an undo.
- The Advisor page warns when that timer passes 7 days, and the advisor chat
  can see it.

## v1.23.1 - 2026-12-26

### The Ledger finds the buy price of things you held for a while

With a 7, 30 or 90 day period selected, the Ledger ignored purchases older
than that period, so selling something you had held for longer showed no buy
price and no profit. The period now only decides which sales are listed.
Purchases are looked up in your whole history. Materials bought before the
period now also count at their real price in build costs.

### Enter a buy price after the sale

For sales with no purchase on record (contracts, loot, anything bought before
tracking began), **Set buy price** in the Ledger's Transactions view, or in an
item's details, takes one price for all of that item's unmatched sales, or
just the ones you tick. It accepts amounts like `202.5m`. A recorded purchase
is always used first, and an entered price can be changed or removed.

### Sync warnings that say what is wrong

- A corporation your characters have left is no longer reported as unsynced.
  Its past trades stay in the Ledger.
- Build jobs that can't be read are reported once per corporation, apart from
  unsynced wallets, with the role EVE requires.
- Failed syncs say whether a role or a new sign-in would fix them.
- Corporation jobs are tried with every character in the corporation, not only
  the first one that could read its wallets.
- The background sync also picks up wallets whose build jobs had never been
  read.

## v1.23.0 - 2026-12-26

### Hold-or-sell advice from what the price really did

The Advisor used to assume a target price would arrive in about 30 days when
an item had no recovery record, and said "hold" on the strength of it. It now
replays the item's own history: after past days priced like today, how often
did it rise that much within 90 days, and how long did that take? Days it
never got there count as a full 90-day wait.

- Holdings show the chance of reaching the target, the expected wait, and the
  day after which waiting stops paying. Holds expected to take over 30 days
  carry a **Long hold** warning.
- With too little history the verdict is "review", with the break-even day.
- Setting a target on Positions or Orders shows the same record before you
  save it.
- Accumulate shows how often each target was really reached, and ranks
  targets that were rarely met lower.
- The in-app Advisor and Claude Code get the same figures, and
  `get_item_market_profile` takes an optional target price to check.

### Batches worth building, from what you already own

**Industry > Find blueprints > Suggested for you** proposes whole batches
instead of ranking blueprints one run at a time.

- Each batch is sized to what sells in 30 days at a tenth of the market,
  minus what you already have in stock, listed or in production. Runs can be
  changed before you create the batch.
- Materials in your hangars, character and corp, are used first. They are
  charged at market value, so owning them lowers the cash needed but never
  makes a batch look more profitable. Units kept back by a holding rule,
  aboard ships, or needed by an open batch are left alone, and no unit is
  promised to two suggestions.
- Missing materials are priced both near the build system and at the hub with
  hauling included. Each line says where to buy it, and each batch says what
  the hub trip saves.
- Ranked by profit per day the ISK is tied up. Prices are the lowest of the
  30-day average, the 7-day average and today's.
- The Advisor and Claude Code can read the last run with
  `get_build_suggestions`.

### Hauling routes worth flying

**Find trades > Hauling** loads one ship between every pair of Jita, Amarr,
Dodixie, Rens and Hek and ranks the trips by ISK per hour of flying.

- Each trip lists what to buy, how many, the most to pay, and whether to sell
  to buy orders on arrival or list. The list copies into EVE's multibuy.
- You set your cargo, budget, minutes per jump and what an hour of your time
  is worth. Trips below that are greyed out.
- Listed units are priced at what the item has really traded for and limited
  to a tenth of demand. Buy orders far above the going rate, or with a
  minimum volume, are ignored as likely scams.
- Shows the load for the way back and systems with recent kills.
- The Advisor and Claude Code can read the last run with
  `get_hauling_routes`.

### Items in the news

**Intel > News** reads EVE's official patch notes, dev blogs and news and
lists the items they name: what was said, whether it reads as stronger,
weaker, new or a supply change, and how far the Jita price has moved since.
These are guesses from the wording. It is a list to watch, not buy advice.
The Advisor and Claude Code get the same list, and can read a post, with
`get_eve_news`. The app fetches these feeds from www.eveonline.com.

### One net worth, wherever you see it

The character window worked out its own net worth from the wallet and sell
orders, and left out everything in your hangars. It now shows the same figure
as Home, or that character's part of it. The Advisor shows it too, with the
capital it reviews stated underneath.

### Positions opens at once, with stockpiles and hub pricing on the page

Positions waited for hangars, orders and the whole Jita sell book, one after
another, before showing anything.

- It opens with the last figures and swaps in fresh ones when they arrive.
- Characters' hangars and orders are read at the same time, and a list of up
  to 150 items is priced item by item instead of downloading all of The Forge.
- A line at the top says which stockpile items are below their minimum, opens
  into the list, and copies the shortfall for Multibuy.
- **Price at hubs** sends everything you hold but haven't listed to Price
  Audit, or just one item from its details. Price Audit now keeps its item
  list when you switch pages.
- Stockpiles and Price Audit keep their own pages for the rest.

### Build it instead, in one click

A batch step short of something you own the blueprint for used to only say so.

- **Build … instead** on the step (or on the material inside it) adds a build
  step for exactly what's missing, puts its materials on the shopping list,
  and tells you what building and buying would each cost.
- It uses that blueprint's own ME/TE, builds where the step that needs it is
  built, and uses parts already in your hangars. If your copies run out of
  runs, the rest stays on the buy list.
- To undo it, choose **Buy it instead** from the new step's ⋯ menu.
- Steps that wait for a component now sit in a later stage instead of under
  "can start now".
- Cancelled steps no longer add their materials to the shopping list.

## v1.22.4 - 2026-12-22

### No more false "App server: unreachable"

If a reverse proxy once answered for the app with a page of its own, the
browser could keep that page and go on showing "App server: unreachable" and
"SDE: loading..." while everything was working. The app no longer reads its
API replies from the browser cache, and the server marks them as not to be
stored. Reload the page after updating; there is no need to clear the cache.

## v1.22.3 - 2026-12-15

### Ships in use count toward your total again

v1.22.2 stopped advising you to sell the ships you fly, but it also dropped
them from the Advisor's total. They are back, on their own line: **Ships in
use** sits beside Holdings and Kept back in the total breakdown. Assembled
ships and what is fitted to or carried in them are valued at hub price after
fees, with no carry cost and no sell verdict. Partly fitted stacks are split,
so 30 drones with 15 in a bay show "15 in use" and only the other 15 are
judged.

## v1.22.2 - 2026-12-15

### Your own ships are no longer "holdings"

The Advisor, capital review and Positions tab counted an assembled ship in
your hangar as stock, so they suggested selling the Golem you fly. Assembled
ships and everything aboard one (fitted modules, cargo, drones) now count as
in use: left out of holdings, and not reported as missing stock or a loss
either. Packaged hulls are still stock.

## v1.22.1 - 2026-12-14

### Data from other browsers comes back

Each browser used to get its own user ID. Since v1.14.1 a browser that signs
in joins your existing one, but whatever it saved before that stayed behind,
invisible from every browser. On first start this version moves it all to
the user with your logins: industry projects and tasks, holding rules,
stockpiles, Today plans, wallet history, settings and more. Where both have
the same item, yours is kept; duplicate wallet history is dropped.

It also repairs private fields (wallet journal descriptions, industry job
notes, corp journal descriptions) that the September account merge moved
without re-encrypting, which left them unreadable.

- A backup is written next to the database first
  (`flipper.db.bak-pre-user-merge-<date>`), and only when something changes.
- Never runs on hosted installs, or when more than one user has logins.
- Values that cannot be decrypted are left where they are, untouched.

## v1.22.0 - 2026-12-14

### Advisor and Claude Code see your whole economy

Six new read-only tools for the in-app Advisor and for Claude Code over MCP.
Each covers every signed-in character. A character whose login expired or
lacks a scope shows up as a warning that says to re-authenticate, and the
rest still return.

- **get_net_worth**: totals by character and corporation, including corp
  wallet divisions the capital review leaves out, the largest assets, and
  the last 30 days. Uses a snapshot under an hour old, else recomputes.
- **get_industry_jobs**: what is actually running in EVE, jobs ready to
  deliver (ESI reports finished jobs as active until delivered), facility
  names, and manufacturing/science/reaction slots used against what each
  character's skills allow.
- **get_pi_colonies**: stalled colonies first, programs expiring within
  24 hours, ISK per day, ISK per day lost to expired extractors, and
  colonies used against each character's maximum.
- **get_lp_balances**: LP per corporation summed across characters, with
  who holds it, plus corporation LP you type in the LP Store tab
  (**Corp LP** button; ESI cannot read corporation LP), reported as
  entered by hand with its date. The LP Store tab still does the
  valuation.
- **get_skills_summary**: order slots, trading skills, industry slots, PI
  colony maximum, and the training queue, which is flagged when empty or
  paused. Reads the skill queue (scope already granted; no re-login).
- **get_plex_market**: PLEX price, spread, 30/90-day position, trend,
  signal, and ISK per Omega month, using your saved fee settings.

### Static data keeps itself current

The SDE used to be downloaded once and never again. The server now checks
CCP daily and installs a newer build in the background without a restart.
A failed download never touches the working copy. The status bar's SDE
tooltip shows the build and last check; click it to check now.

### Security

- **Creating a Claude Code token now needs an EVE sign-in.** Clicking
  create opens the EVE login. The token is only made if you sign in with a
  character already linked to this install; the dialog picks it up when you
  are done.
- **Station AI API keys are stored on the server, encrypted,** instead of in
  the browser. Existing keys move over by themselves the next time the
  Station AI or Advisor panel opens.
- A local AI provider (Ollama, LM Studio) whose name resolves to a public
  address is now refused before any connection is made.

### Industry

- Five decryptors had the wrong item IDs, so Analyze priced and listed the
  wrong one. Fixed.
- The Profitable Blueprints scanner prices decryptors from the live market
  instead of a fixed estimate.
- BPO cost is left out of batch cost.

### Reliability and speed

- Wallet journals sync for every signed-in character every 6 hours, not
  only the first install user at startup.
- Many requests for the same market data share one ESI fetch, and one
  caller giving up no longer fails it for the others.
- A crash in one tab shows an error in that tab instead of blanking the
  app.
- Station Trading no longer re-renders the whole tab every second, and
  Stop now cancels an operator-mode scan.
- Station AI replies stream more smoothly.

### Fixes

- CSV exports quote every cell properly, and cells that a spreadsheet would
  run as a formula are made safe.
- Dragged column order in scan results is remembered, and the stale-cache
  badge appears when the cache expires.
- Rows with missing values sort last instead of scrambling the order.
- Switching FW campaigns quickly no longer shows the wrong campaign; a
  partly failed "record lots" reloads to show what was saved.
- When the server says you are signed out, the page notices.
- Orders and holdings of items newer than the SDE showed a blank name or
  "Type #id". They are now named through ESI, the same way on character
  and corp orders.
- Orders at player structures showed "Location <id>". They now show the
  structure's name when your character can see it, else "Structure <id>".

## v1.21.0 - 2026-12-13

### New: connect Claude Code to your data

Claude Code (or any MCP client) can now read your EVE Flipper data with the
same read-only tools the in-app advisor uses: capital review, open orders,
Checklist, item price history, buy-the-dip and station-trading results,
trade record and industry batches.

- In **Advisor**, click the plug icon, create a token and run the one
  command it shows. Then ask Claude Code things like "where is my ISK tied
  up?" and it reads the answer from your install.
- Tokens are shown once and stored hashed. The dialog lists each token
  with when it was last used, and revokes it with one click.
- The endpoint is `/api/mcp`. Open EVE Flipper at the address Claude Code
  will reach (e.g. your server's LAN address) before creating the token,
  so the command points at the right place.
- Read-only: nothing can place orders or change your data. Turned off on
  hosted installs.

## v1.20.0 - 2026-12-13

### New: Advisor tab

A new **Advisor** tab (under Money) answers "where is my ISK, and what
should I do with it?"

**Where your ISK is** prices every holding against what the same ISK would
earn if it were working: your measured return from the Checklist, or
0.25%/day until you've run it.

- Each row shows what the item costs you per day to hold, how long it
  would take to sell, where its price sits in the past year, and a
  verdict: Sell, Hold, Declining, Target met, or Review.
- **Listed stock counts.** Items on sell orders and items with no purchase
  record are included, so the total matches what you actually have.
- **Where it is:** station, container, cargo hold or corp hangar, which
  character or corp holds it, and how many are on sell orders.
- **Keep back:** reserve some or all units of an item (e.g. keep 1 of 5,
  "moving to mission hub"). Kept units are never advised for sale. This is
  the same reserve Positions and the Checklist use.

**Advisor chat** answers questions by reading the app's own data: your
capital review, open orders, Today plan, item price history, buy-the-dip
and station-trading candidates, trade record and industry batches. Its
numbers come from those reads, not guesses.

- Works with OpenRouter or a local OpenAI-compatible server (LM Studio,
  Ollama, llama-swap). The model needs to support tool calling.
- The settings gear loads the server's model list into a dropdown. If
  EVE Flipper runs in Docker, use your PC's LAN address, not 127.0.0.1.

## v1.19.0 - 2026-12-10

### Industry opens on your current batch

Industry is now built around the batch you're working on rather than a list
of projects.

- **Batch page first.** Industry opens on the current batch: what to do
  next, its steps, materials, and the sell floor. A switcher at the top
  handles two batches running at once; **All batches** lists every batch
  with Open, Archive and Delete.
- **Steps tell you what to do.** Each step shows one main action plus a ⋯
  menu, and says why it's stuck (missing materials, waiting on another
  step, no blueprint).
- **Materials** are grouped and priced, with a Missing column.
- **Scanner:** settings fold into a one-line summary, and a new
  **Days to sell** column (it follows the runs you edit on selected rows).
  The suggested runs now aim to sell within 30 days instead of 90.
- **Deleting a batch** asks a simple yes/no instead of making you type its
  name.

### New: steps track your EVE industry jobs

Steps now follow your real jobs in EVE. Your characters' jobs are read,
plus the corp jobs your characters installed (needs the Factory Manager
or Director role).

- A job counts toward a step when it's the same activity and item and was
  started after the batch was created (an hour's grace). Any split works:
  20 jobs of 10 runs fill a 200-run step.
- Steps go to running, part done and done by themselves. When two batches
  need the same item, the oldest batch is filled first.
- **Manual fixes when it guesses wrong.** Set a status yourself and that
  step stops following EVE until you choose **Track from EVE again**.
  Expand a step to see its jobs, mark one **Not this step**, or **Count
  another job**. The batch's "N EVE jobs not counted here" list lets you
  point a job at a step or ignore it.
- Syncs when a batch opens, every 5 minutes, or with **Sync now**. On a
  hosted install it syncs only when you click Sync now, because syncs count
  against the scan quota.

### New: batches use components you already have

When you add items to a batch, it checks your hangars (corp hangars
included) for the components it plans to build. Components you have
enough of come from stock, with no build step and no raw materials for
them; if you have some, only the rest is built. Stock is shared across the
items in the batch so nothing is counted twice.

### Fixes

- The sell floor now prices at the station or player structure you
  picked, instead of failing with "unknown station" for structures.
- "At plan" on the sell floor allows a 1% tolerance and no longer shows
  "−0.0%".

## v1.18.1 - 2026-12-09

### Fix: app server could freeze after a restart

Right after the app started, opening Home could freeze the app server: the
top bar showed "App server: unreachable", station lists stayed empty and
scans returned nothing until the app was restarted again. ESI was not
involved. Reading the wallet journal (and the ISK/h past sessions list)
waited on the app's own database while holding it. Both now finish reading
before they decrypt anything, so the freeze can no longer happen.

## v1.18.0 - 2026-12-09

### New look

The whole app has been redesigned. Nothing you could do before has been
removed from the screens you use, but some things moved.

- **Sidebar instead of the tab strip.** Pages are grouped under Trade, Money,
  Assets, Industry and Intel. Each page shows its sub-tabs as one switch in
  its header: Find trades (Radius, Regional, Station, Contracts, Accumulate),
  Ledger (Trade Journal, Transactions, Wallet), LP & FW, and so on. The
  sidebar collapses to icons and remembers the choice.
- **One theme.** Dark and light replace the six faction palettes and the
  custom palette editor; Settings > Theme is now mode and font size. Older
  saved palettes and layouts still load.
- **Interface customisation removed.** Profile presets, the adaptive and
  role-aware cockpit, workspace templates and the community gallery are gone.
  Your other stored preferences are kept.
- **Settings in five sections:** General, Fees & taxes, Characters, Scanners
  and Data.
- **Watchlist** is now a page in the sidebar instead of a popup.
- **Find trades** folds the scan parameters into a one-line summary you click
  to edit.
- Every page and popup uses the same cards, buttons and green/amber/red for
  profit, warnings and losses.

### New: Home shows your net worth

**Home** now opens on net worth across every character and their player
corporations: wallets, assets at average market price, sell orders and buy
order escrow. A daily snapshot builds the trend. It also shows where the ISK
sits, who holds it (corporations can be left out), trading and manufacturing
profit, daily profit, the best and worst items, and what needs attention.
One 7d/30d/90d switch drives every figure. Blueprint copies are not valued.
The old Today screen is the **Checklist** tab next to Home.

### New: character groups

Save named groups of characters in Settings > Characters and pick the active
one in the top bar. All-character views (positions, orders, PI, ISK/h auto
start/stop, the checklist) then follow that group. Net worth still counts
everyone.

### Security vault

The app now sets up the standard, machine-protected vault by itself the first
time, so the vault choice dialog is gone. If you chose a private vault, you
still unlock it as before. "Keep ESI tokens out of the browser" is in
Settings.

### Fixes

- Risk loss cards no longer show a doubled minus sign.
- Manufacturing has its own colour in the Ledger instead of one close to the
  Combined colour.

## v1.17.0 - 2026-12-07

### New: ISK/h tab

**Log in again once after updating.** The app now asks EVE for one more
permission, `esi-location.read_online.v1`, to see whether your characters are
logged in to the game. Until you log in again everything else in the tab
works; only the online dots and automatic start/stop wait for it.

A new **Journal → ISK/h** tab measures what a play session actually earns,
across one character or all of them.

- **Sessions count loot, not just the wallet.** Start a session before you
  undock. The rate is the wallet change plus the market value of items gained
  (loot, salvage) minus items used up (ammo, drones, a lost ship). Selling loot
  mid-session nets out. Transfers between your own characters are ignored.
- **Without a session** it falls back to the wallet journal over the last 1h,
  2h, 4h or 24h: bounties, ESS, missions and sales, broken down by type.
- **Online dots and auto start/stop.** A dot per character shows who is in
  game. With auto on, a session starts when every character shown is online
  and stops after they have all logged off, timed to the last logout. The stop
  waits until ESI has refreshed the asset lists (up to an hour) so the last
  loot is counted. Works while EVE Flipper is open in a browser.
- **Past sessions** are kept with their duration, net ISK and ISK/h.

Items are valued at CCP's average market price; blueprint copies are left
out. ESI updates assets up to an hour late, so loot appears in a running
session with that delay; the tab shows how fresh the asset data is.

## v1.16.0 - 2026-09-24

### New: LP Store tab

**Log in again once after updating.** The app now asks EVE for one more
permission, `esi-characters.read_loyalty.v1`, to read your LP balances. Until
you log in again the tab still works; you type your LP instead.

A new **Trade → LP Store** tab values every offer in a loyalty-point store per
LP, each way it can be turned into ISK, side by side:

- **Instant** -- sold into buy orders, after sales tax.
- **Listed** -- listed at the best sell order, after broker fee and sales tax.
- **BP sale** -- for blueprint copies, sold on contract at the median asking
  price per run of current single-copy contracts (no market fees). Set your
  own price per run in a row's details to override it.
- **Build (instant / list)** -- the copy built (ME 0 / TE 0, with the Industry
  tab's build system, structure, rigs and build/buy mode) and the product sold.

The **Best** column picks the highest, says how to realise it, and shows the
profit from one redemption.

What it gets right that other LP tools don't:

- **Required items cost what they cost.** Tags, chips and supply packages are
  priced at their cheapest Jita sell order. At current prices the 8 Federal
  Strategic Materiel Supply Packages on the 10-run Raven Navy Issue offer are
  about 1.4B ISK, which puts that offer deep in the red. An item with no sell
  order makes the offer "?" rather than free.
- **A blueprint's runs are counted.** A store offer's quantity is the runs on
  one copy, and every value uses them.
- **Real build costs.** Job install, structure and rig bonuses and component
  build-or-buy all come from the same engine as the Industry tab.
- **Liquidity is shown.** Vol/day (30-day average) sits beside every offer.

Every value explains itself: hover it, or open the row, for the full sum --
each material with its price, job install, build cost, the sale, broker fee
and sales tax with their rates, net, the offer's cost, and the profit behind
the ISK/LP.

**The basket.** Tick offers and set how many times to redeem each. The tally
adds up LP against your balance, ISK needed and expected profit, warns when a
selection is more than a week of the market's volume, and **Copy multibuy**
gives one paste of every required item across the basket, merged by type --
optionally with the build materials for the blueprints you mean to build.

Offers sort on every column, filter by kind, minimum ISK/LP and minimum
volume, and search matches name, category, group and market group -- "ammunition"
finds all the ammo.

The store picker lists the four militia corporations and every store you
hold LP with. The first analysis after starting the app takes about a minute
(it reads The Forge's blueprint-copy contracts); later ones take about a
second.

## v1.15.1 - 2026-09-23

### Improved: FW Supply's Lots tab is where you work a shipment

Recording rows from the gaps list used to create lots already in `bought`,
committing budget before anything had been bought. New lots now start in
`planned`, which consumes no budget; advancing a lot to `bought` is what
commits it.

The Lots tab also gains what used to mean going back to the gaps list:

- **Add selected to multibuy** -- copies the selected lots at their remaining
  quantity, so a partly sold lot only asks for what is left to move.
- **Copy selected sell prices** -- the same grid-snapped price list the gaps
  tab copies.
- **Editable quantity and unit cost** -- change a lot's size after recording
  it, or set its cost to your build cost if you manufactured it instead of
  buying in Jita. Saves on Enter or when you leave the box; Esc cancels.
- **Prices follow the plan** -- a lot not yet on the market shows the current
  plan's sell price, marked ↻ with the recorded price on hover when the two
  differ. Copying the sell prices saves the new price onto the lot. Regenerate
  the plan to refresh them; listed lots keep their own price, since the
  in-game order is what is actually on the market.

## v1.15.0 - 2026-09-21

Continues v1.14.1's identity fix. That fix made a second browser converge on
the same `user_id` as the first, which only helps for data that was already
server-side. Five things weren't: they lived in whichever browser last set
them, so logging into the same character elsewhere still didn't show them.

### Fixed: PLEX alerts, Station Trading, PI Factory, presets, and order-desk prefs now follow your login

PLEX alert thresholds, Station Trading's working system/station/discount
target/ignored categories, and PI Factory's settings panel move into
AppConfig alongside everything the identity fix already covered. Scan
presets and PI Factory's factory-line portfolio get their own server-side
homes -- a saved preset or a tuned factory list now shows up on the next
computer you open the app on, reorder included, the same way a holding rule
or an Accumulate target already did. The Order Desk's sort/filter/threshold
prefs move too, so the top-bar pill's badge count and the tab it links to
read the same numbers instead of two independent copies that could disagree
across devices.

A same-session PLEX alert edit also used to need a page reload to take
effect -- the notification checker and the settings panel each kept their
own copy of the thresholds. They now share one, so an edit applies on the
very next dashboard refresh.

Layout-only state (Station Trading's column widths, the operator panel's
size) stays local -- that was never data worth following you, just how wide
you like a panel on this particular screen.

## v1.14.1 - 2026-09-18

### Fixed: a second browser didn't see your data

Every browser gets its own random identity cookie the first time it hits the
server; SSO login only ever attached a character's ESI token to whichever
cookie the browser already had, without ever checking whether that character
had logged in from somewhere else before. On a hosted/Docker deployment
reached from more than one computer, logging into the same EVE character on
a second browser silently forked a second, empty account -- none of the
first browser's holding rules, Accumulate targets, industry projects,
config or watchlist were there, and the two never converged.

Login now checks whether the character signing in already has a home under
a different id and, if so, adopts it before anything is saved -- so the
second browser lands on the same data as the first the moment you log in,
rather than starting over.

## v1.14.0 - 2026-09-18

A new tab: FW Supply, for stocking a faction warfare destination against a
warzone that is actually destroying stock, with prices that never gouge and
quantities you can always override.

### New: FW Supply

Reads a militia's own warzone -- which systems it holds, what dies inside
it -- and turns that into a buy list. A staging ring picks a destination
station within N jumps of the frontline, ranked on market depth, FW-item
overlap and distance, with pinned/excluded systems and a badge for the four
bulwark capitals (Mehatoor, Onnamon, Intaki, Amo). The gap table prices every
destroyed type against the destination's own book -- a markup ladder derived
from its paired sales, clamped by category ceilings that are a ceiling and
never a floor -- and sizes it against a 7-day destruction rate, or an
optional 30/90-day window shown side by side rather than blended, so a spike
and a staple read differently.

Destruction is a proxy for demand, not demand itself: a minimum-lot floor by
price band (50/30/15/5 units under 100k/1m/1.5m/5m ISK) keeps a genuinely
slow-moving type off the shelf at "2 units," capped at 10x what the cover
math alone would ask for so the floor cannot stretch past what evidence
supports. Included/Excluded per-item overrides are your judgment overriding
the model's for the cases it cannot see on its own -- T2 ammo or a
microwarpdrive worth stocking despite a competitor sitting under cost, or a
free-issue starter item whose kill count is pure noise.

Every row is a suggestion, not a gate. A checkbox drives the buyer's
multibuy, the seller's price paste and lot recording directly, and no
verdict disables it -- a "covered" row is a claim about existing stock, not
a claim that there is no trade. A row the engine sized at zero opens with a
quantity pre-filled from its own destruction rate over the cover target
(capped at the same minimum-lot floor), rather than empty or guessed from
kill count -- a handful of killmails can each carry a fit's whole ammo hold,
so kills alone would suggest bringing 2 rounds where 2,278 a day actually
move. Any quantity, computed or typed, is yours to reduce or raise before it
ships; price is never invented, only ever the engine's own where one was
reached. Toggling an override re-prices immediately rather than waiting on a
Regenerate you would have to remember to click.

Fees are resolved from the seller's own Accounting and Broker Relations --
the same profile every other realized-profit surface in the app already
reads -- and lots, orders and the order desk round out the loop: recording a
lot is the moment a plan becomes capital, and the campaign's own order-desk
view reconciles what is actually listed against what the plan called for.

### Fixed: a corp order's fees borrowed nobody's skills

The order desk's fee-aware relist math already read Accounting and Broker
Relations off a character -- but a corp wallet order has no owning
character, and the fee rate it was charged came from whichever character's
session happened to be open, not from whoever actually issued the order.
Corp rows now carry the issuing character explicitly, and NPC-seed detection
(a 365-day order never reprices, and a seed under cost is a wall no undercut
clears) moved onto the order type itself so every caller shares one
definition instead of reimplementing it.

## v1.13.0 - 2026-09-16

The order desk learns the difference between a bid that is failing and a bid that
is waiting, prices the capital a reprice would commit, and shows margin on both
sides of every move it advises. Accumulate stops looking at one window.

### Fixed: buy competition stopped at your own station

Every buy row was measured against the orders sitting in your own station and
nowhere else. ESI's `range` field was never parsed, so a region-range bid parked
three systems out was invisible to the desk while outbidding you for every unit a
seller at your station wanted to move. Position, queue-ahead and every ETA built
on them have been optimistic the whole time.

Buy rows are now built from the region's book, filtered by whether each competing
bid actually reaches your station: `region` always, `station` only the same
station, `solarsystem` only the same system, a numeric range by gate jumps through
the existing BFS cache. An empty or unparseable range is read as station-only,
which is the conservative reading and matches the old behaviour. Sell orders are
always station-range in EVE, so sell rows are untouched.

This is the one change here that can make the tab *more* pessimistic. The row
drawer names how many of the orders ahead of you are not at your station, so a
surprising position can be checked against the in-game market window before the
rest of the desk is trusted.

### Orders: a parked bid is a decision, not a defect

A lowball is by construction at the back of the queue, so the whole station sat
in its queue-ahead and its ETA ran to years -- and the desk reported the defining
property of the order as a fault, every time, with a huge margin ensuring nothing
stood in the way of "reprice".

A buy row 20% or more under the best reaching bid (`Lowball %` in the prefs strip)
now reads `hold -- parked bid: N% under best`. Queue depth, ETA and expiry-driven
reprice advice stand down; the margin and capital guards still run, because a
parked bid that has gone underwater is still worth saying out loud. Expiry is not
swallowed: a lowball inside the expiry window returns `review -- parked bid
expiring`. A patient-bid flag on the item forces the verdict for a bid sitting
closer in than the threshold.

The drawer also suggests one: the item's 10th-percentile daily average over the
trailing year, with the share of the last 365 days it would have filled on, which
is the only honest fill-odds statement daily bars support.

### Orders: what a reprice would commit

The only economics on a reprice was the price concession. 100 units bid at 50k
with the book now at 500k passed every check -- margin at the new bid was +9.2%,
comfortably over the floor -- while committing 45M ISK more than the order holds
today, at a price near the top of everything the item traded all year. The spread
is momentary; the price level is not.

Buy rows now carry the notional at the suggested price, the ISK the move would
add, and where both your price and the suggested one sit in the item's own year.
Two new `review` verdicts: the raise exceeds `Reprice jump %` of your own price
and adds capital ("book moved +900%: this is a new buy at 500.0k, not a reprice
-- 45.0M more ISK committed"), or the suggested price would sit at or above the
85th percentile of the item's year. `review` rather than `cancel` deliberately --
the trade may still be right, and the expander already prices cut, hold and move.

The distribution comes from the derived market cache, not the 90-day history
table, which is a RAM budget for the blueprint scanner and could never satisfy
the percentile sample gates. A price-rank lookup was added so a cached ladder
that has lost its sorted series is still answerable.

### Orders: margin before and after

The after-reprice margin already existed and was deliberately hidden. It is now
on the row: the Margin column reads `+9.2% -> +1.1%` when a move is advised,
coloured on the number you would end up with, and the drawer gains a Margin &
risk group -- basis, both margins, cost basis or exit price, added capital, both
percentiles. A new warning fires when the after-margin is positive but under your
floor: the action stands, the row shows a triangle, and the reason says the margin
drops. The break-even guard is unchanged.

A `hold` row shows one margin number, not a before-and-after pair. The suggested
price is computed from the book for every row whether or not the desk advises
acting on it, so "a different price exists" was never evidence of a proposed move;
the pair now renders only on the verdicts that are about a price, and never on a
parked bid, whose suggested price sits ~40% above it by construction.

### Orders: a price you set by hand

Reusing the holding rules, per type -- a target pinned to an order id would
evaporate on the next relist, since that mints a new id. Migration v51 adds a bid
ceiling and the patient-bid flag alongside the existing target price.

- A sell row is never advised below your target: `hold -- below your target of
  620.0k (market 540.0k, 87% of the way)`.
- A buy row is never advised above your ceiling.
- **A fourth margin basis.** A sell row with a target but no cost basis was
  measured against nothing and reported a dash -- and every margin-driven branch,
  the break-even guard included, stood down on exactly those rows. It is now
  measured against the target, so the guard has something to work with.

The drawer carries the editor: a price input, the five named percentile chips
quoted against the order's own region, the patient-bid checkbox, and Clear. A row
with a rule shows a lock beside its badge. This is the same rule Positions and
Today read -- set it once.

### Orders: buy orders away from the trade station

Placing buy orders one station off Jita with a system range is common practice for
the broker fee, and those rows had no margin at all: the exit was looked up in the
book at the order's own station, where there is often nothing to sell into.

A buy row's stock is now assumed to be sold at the configured trade station, with
the region's canonical hub as the fallback, and the trade station wins over a
local sell book rather than merely filling in for a missing one -- where stock gets
sold is a decision about the trade, not a consequence of which backwater happens to
have one hopeful order standing in it. The region's orders were already in memory,
so this costs no extra request.

The drawer names the station the exit was read at when it is not the order's own.
Hauling is not modelled, and that label is what stops a hub margin reading as a
local one.

### Accumulate: 30, 90, 180, 365

The sweep was never looking for the yearly low -- it was today's daily average as
a percentile of the trailing 365 days, accepted at or below the 25th. One window.
An item that dipped hard over the last month but trended up over the year was
structurally invisible, and an item near its yearly low after six months of
grinding down looked identical to a real dip.

Percentiles are now computed over four windows. The absolute sample gates that
made a short window impossible scale with the window length, pinned so 365
reproduces today's numbers exactly. A candidate is cheap when *any* window puts it
at or below the threshold -- but one that qualifies only on a window shorter than
a year must additionally clear the not-declining and bounce-record gates as hard
blockers, because a one-month dip with no recovery history is a falling knife.

The exit target is the lowest median among qualifying windows rather than always
the year's: the conservative exit is the one the item has genuinely traded at
recently, which keeps the minimum-upside gate honest instead of letting a
year-old median manufacture it. The reason names the window it qualified on, and
each row shows a compact 30/90/180/365 strip, so the shape -- cheap everywhere
versus cheap only on 30 days -- is readable at a glance.

### Known limits

- **Hauling is not costed.** A margin quoted at the trade station for stock bought
  elsewhere ignores freight and time. The station label is the warning.
- **Region-wide orders are still typed into EVE by hand.** ESI has no write scope
  for market orders; the desk reports the range and advises on it.
- **The flow model still scales fill by your station's share of regional depth**,
  which is arguably wrong now the competing book is region-wide. Moving the queue
  and the flow model together would make it impossible to tell which one moved an
  ETA; the ETAs from this release are the baseline for that change.
- **Competing bids' minimum volume is ignored**, so queue-ahead slightly
  overstates against bids that will not take a small fill.

## v1.12.2 - 2026-09-12

Positions learns where your stock actually is, and stops counting stock you do
not have.

### Assets -> Positions: where it is

Rows said "1,277 Multispectrum Coating II" and nothing about where any of it
was. You cannot sell what you cannot find, and a stack spread over three
stations and a container is a different job from one sitting in Jita.

The biggest pile now shows under the item name -- station, container, and a flag
like CorpSAG1 when it matters -- with the full spread in the row drawer. The row
stays aggregated across stations, because a cost basis belongs to the stack and
splitting it would report four different average costs for the same item.

- **Containers are named.** Not "Station Container" but whatever you called it.
  Resolving that needs a separate request per owner, so it only asks about
  containers actually holding something on the list.
- **Corporation hangars are read too.** Positions are built from every wallet,
  so corp-bought stock was already in the rows; without corp assets it appeared
  as a holding with a cost basis and nowhere to be.
- **Ship-borne stock is excluded.** A module in a fitting slot, ammo in a hold,
  drones in a bay -- none of it is for sale, and prompting to list it is worse
  than silence. A ship anywhere in the chain counts, so a can inside a freighter
  is still cargo.

### Fixed: the ledger was counting stock you no longer own

Positions come from the FIFO trade ledger, not from your hangars: a row exists
because a purchase or a manufacturing job was seen and enough disposals were
not. Nothing ever confirmed the stock survived. Output consumed as an industry
material, reprocessed, or sold before tracking began all leave a holding the
ledger still believes in -- carrying a cost basis that inflates portfolio value.

Quantities are now reconciled against what you actually hold. Assets are ground
truth for how much; the ledger stays ground truth for what a unit cost. A row
whose hangars hold less is counted down with its cost basis rebuilt, showing the
old number struck through beside the real one. A row nothing holds is withheld
from the list and from the totals, with the count and the removed cost basis
reported on the page rather than dropped silently.

Two things this had to get right. Stock sitting in a sell order is out of the
hangar and absent from the asset list, so listed quantity is added back before
comparing -- otherwise a fully-listed holding reads as gone. And corrections only
ever go downward: holding more than the ledger knows about is untracked stock
with no cost basis to price it by, and inventing one would corrupt the figure the
tab exists to show.

Nothing is reconciled unless every hangar was read successfully. A partial read
cannot tell "sold" from "in a hangar we could not see", and the response now
says so instead of letting a missing scope look like missing stock.

### Known limits

- The underlying cause of the overcount, in at least one case, is a trade
  history split across more than one internal user record from successive
  logins: the FIFO runs per record, so one may hold the manufacturing jobs while
  another holds the sales that cleared them. Reconciliation corrects Positions;
  it does not merge the records, so the Trade Journal can still under-report.

## v1.12.1 - 2026-09-12

Follow-ups from using v1.12.0 in anger: a warning that could not be cleared, two
tables that never learned to hide the rows you do not care about, a faster way to
reprice, and Accumulate finally remembering why it told you to buy something.

### Fixed: "1 wallet has never been synced" that syncing could not clear

The Trade Journal synthesises a placeholder warning when no corporation wallet
row exists, so that a corp archive which has genuinely never been synced can
still report itself and bootstrap. But corp access is only discoverable by
attempting the fetch -- a 403 means the character lacks Accountant -- so that
placeholder could not tell "never synced" from "no corp wallet to sync". Anyone
without a corporation, or without the role, saw the warning permanently, and
syncing could not clear it because the row it waited for could never be written.
A completed wallet sync is proof corp was attempted, so the placeholder now fires
only before the first sync.

### Accumulate remembers the exit price

The scan worked out a target -- the yearly median -- showed it, and forgot it. So
when the buy order filled, the stock arrived in Positions with no memory of why
it was bought, and Today, seeing unlisted inventory, would offer it for sale at
whatever the market was paying that day: exactly the trade the scan argued
against. Each row now has **Hold to target**, which writes a holding rule.
Positions then shows the holding waiting on price and Today keeps it out of the
sell queue until the target is met.

### Accumulate prices the round trip the way you actually trade it

The upside figure mixed two conventions: it charged the current sell-order price
to get in, and credited the median *traded* price on the way out. Nobody
accumulates that way -- you place a buy order and fill near the bid, then post a
sell order and are paid near the ask. Both legs were mis-stated, in opposite
directions, and the error was invisible.

ESI cannot fix this; its history records what executed, never what was quoted.
The Fuzzwork order-book archive carries both sides at one instant going back
years, so each row now also shows what the recovery is worth with orders, using
that item's own median spread measured across stored books. Shown for
information: the filter still tests the conservative figure, so a new data source
cannot by itself make the scan recommend more. It needs an archive import to
appear at all, and says so by staying absent rather than showing a zero.

### Two tables learned to hide what made you nothing

- **Trade Journal -> Summary, per item.** This table had no filter at all, and an
  item bought but not yet sold reports a combined P&L of exactly zero -- so on a
  real ledger the list was mostly inventory rather than results. Now filtered by
  default, with the hidden count on the toggle. The CSV export follows what is on
  screen instead of quietly disagreeing with it, and an all-filtered table says
  so rather than claiming there is no data.
- **Assets -> Positions.** A "hide fully listed" filter for holdings with nothing
  left to sell. Measured against tradeable quantity, so a stack with reserved
  units -- the ships you actually fly -- hides once everything sellable is listed.

Both reuse one threshold, so two tables on the same page cannot disagree about
what counts as flat. The leaderboard's own filter, under the Journal's Analytics
view, was renamed from "Hide flat" to "Hide 0-profit": it was unfindable rather
than absent, reading as a third sort mode beside the ISK and ROI buttons.

### Orders: Shift+C to walk the reprice queue

Opens the selected order's market window with its new price already on the
clipboard, then moves to the next row -- Shift+C, Ctrl+V, Shift+C, Ctrl+V.

The walk follows the on-screen order so the cursor never jumps out of view, and
which rows are in it is left to the existing action filter rather than a second
hidden rule: set it to "needs action" and this steps exactly the reprice queue.
The first press selects rather than acting, so a stray keystroke cannot open a
market window for an order you never chose, and clicking a row moves the cursor
there. It does not wrap at the end, because silently restarting is how you
reprice the same order twice without noticing. Listed in the shortcuts help, on
the grounds that an unlisted keystroke is folklore.

### Fixed: primary buttons were glaring, and unreadable in light themes

`primary` paired the accent fill with a foreground that inverts to white in the
six light palettes, so the same class put white text on mid-amber -- 3.54:1 on the
default palette, under the 4.5 floor. There is now a per-theme foreground token,
applied to all 27 accent-filled surfaces. The fill was the other half: at full
strength the accent measures 70% luminance in amarr dark, so primary buttons use
the dimmed accent, cutting mean fill luminance across the twelve palettes by 48%.
All twelve now clear AA at rest and on hover, worst case 4.65.

### Also

- Today's capital bar went back to four distinct hues along the axis it actually
  describes -- idle, deployed, held, listed -- after one hue at four opacities
  turned out to be unreadable at two pixels tall. Pairwise colour distance
  checked in both light and dark rather than eyeballed.
- Today's paste price is grouped with thousands separators. The clipboard still
  gets bare digits, because EVE's price field rejects separators, and the
  displayed value is derived from the clipboard string so the two cannot
  disagree.
- [docs/AUDIT_2026_09.md](docs/AUDIT_2026_09.md): a re-audit that verifies the
  August audit's claims against the code instead of trusting them. All five of
  its "fix first" findings were already fixed; its shared-infrastructure status
  was wrong in both directions.

## v1.12.0 - 2026-09-12

Stock you are holding on purpose stops being nagged about, a new scan finds
items trading at the bottom of their own year, and the backtester can finally
see further back than the day you switched recording on.

### Assets -> Positions: hold-until-price, and ships you actually fly

- **A target price per item.** Below it, Today will not tell you to list -- the
  holding moves to a "Waiting on price" summary showing how far it has come and
  what reaching the target is worth. When the hub gets there, the sell action
  returns at the top of the queue marked urgent, because a price you waited
  weeks for can go away.
- **A reserved quantity.** A count, not a flag: owning six Gnosis and flying two
  is the normal case, and a flag would make the other four invisible. Every
  sell-side figure reads the tradeable quantity, so nothing can quietly offer
  the ships you undock in.
- Targets can be typed, or suggested from the item's own trailing year as five
  named percentiles from cheap to peak. A price the item has genuinely traded at
  a quarter of the time is one it can plausibly reach again; cost-plus-40% is a
  number about you rather than about the market. Suggestions are refused outright
  when an item has too little traded history, instead of being computed from
  three weeks and shown with the same confidence.
- Rules are keyed by item, so they survive the FIFO engine recomputing your
  holdings and apply to derived and hand-entered rows alike.
  `manual_positions.target_price` predates this, only ever reached manual rows,
  and nothing ever consumed it.

### Trade -> Accumulate (new tab)

A market-wide sweep for items trading near the bottom of their own year. The
inverse axis to everything else here: Station and Regional Trade look at a
spread right now, this looks at one price across a year. Nothing else in the app
asked whether something is cheap *for that item*.

Four gates, and they are the feature, because the naive version of this idea is
actively harmful -- "cheapest all year" describes a bargain and a dying item
identically:

- **Liquidity first**, on traded volume rather than what happens to be listed.
  An annual low on something nobody trades is not an entry, it is a position you
  cannot exit.
- **Actually cheap**: bottom quarter of its own year, with a price far below the
  yearly floor treated as suspect data rather than a gift.
- **Upside that survives fees**, quoted against the yearly median as the exit.
  Never the peak -- a recovery thesis that needs a new high is not a recovery.
- **A track record of recovering.** Whether dips in this item have measurably
  come back before, and whether the trend itself is falling.

Sizing is capped at a quarter of a week of the item's own turnover, so a
position cannot become the market. The tab shows what was refused and why,
prominently: a short list is the normal outcome and has to look like the filters
working rather than a broken scan. Today carries the top three as a roll-up,
deliberately outside the action queue -- that queue ranks on seven-day ISK per
minute of attention, and a hold that pays out over a month has no honest place
on that scale.

### Paper backtest: the controls say what they do

Twenty-eight settings, each labelled with a two-word abbreviation and explained
nowhere -- "Volume %", "Safety x", "Buy markup %". Every one is a modelling
assumption, and a backtest whose assumptions you cannot read is a number you
cannot use. Each label now carries the sentence describing what it changes,
written from what the simulation actually does with it.

- A short header says which kind of question the window answers, and which three
  settings decide whether the answer is believable: the volume share you assume
  you could have captured, and the buy markup and sell haircut that charge the
  strategy for not getting perfect fills. Left at their most generous, those
  three are how a backtest flatters a strategy that would have lost money.
- Recorded-book mode says up front that it can only replay items and regions you
  have stored snapshots for, and points at Check coverage first. It was the one
  mode that could silently have nothing to work with, and an empty result read as
  a verdict on the strategy rather than as missing data.

### Station Trading can be backtested, with its own execution model

Station Trading had no backtest at all -- the BT button lived in the scan-results
table, which only Radius and Regional Trade use. It has one now, and it runs a
different simulation rather than the same one with different settings.

- **Why a separate model.** The existing recorded-book replay is a taker on both
  legs: it buys from the lowest asks at the source and sells into the highest
  bids at the destination. Correct for hauling, and structurally incapable of
  profit at a single station, where the ask is above the bid by definition.
  Measured against real recorded books, a Tritanium row through that path paired
  twelve snapshots and rejected all twelve, best case -0.26%. The same row and
  the same snapshots through the maker model return nine trades at +0.5%.
- **What it models.** A buy order posted at the best bid and a sell order posted
  at the best ask, so the spread is your margin instead of your cost. Buy markup
  and sell haircut keep their direction but change mechanism: they are now the
  tick you give away to reach the front of the queue. Raise both on a thin item
  and it stops being a trade, which is the honest answer.
- **Quantity comes from flow, not depth.** A maker consumes nothing -- they wait,
  and what arrives is a day's trading. Each cycle is capped by the lesser of what
  the item can be bought and sold at per day, scaled by Volume %. Sizing a maker
  strategy against visible depth is how a backtest concludes you could have
  bought out Jita every morning. An item with no flow evidence produces no
  trades rather than a trade sized off the book.
- **Queue depth is reported, not absorbed.** Each trade carries the volume that
  was resting in front of your order. "You were behind 2.6 million units" is the
  honest reason a spread you can see is not a spread you can capture.
- Controls that only mean something with two markets -- hold days, entry spacing,
  route time, cargo, jump time, safety -- are hidden rather than shown inert, and
  a row whose two venues differ is skipped with a warning instead of silently
  simulated.

### The archive backfill has a button

`POST /api/orderbook/import/fuzzwork` shipped in this release without any UI,
which made recorded-book backtests quietly unusable: the mode needs stored
snapshots, and the only way to create them was to have had recording switched on
already. It now sits under the recording toggle in the backtest window's
Orderbook DB panel, which is the same question asked in the other direction --
that switch collects books from now on, this one reaches backwards.

Two steps, because a plan is a few gigabytes from a service run for free:
Estimate reports the file count and transfer size without downloading anything,
and only then does an Import button appear stating both. It streams progress per
file and can be stopped. Stored and fetched are reported separately, since the
recorder declines a snapshot that duplicates one already held and a file can
contain none of your types -- a low number is usually correct rather than a
failure.

### Fixed: primary buttons were a glaring fill with unreadable text

`primary` was `bg-eve-accent text-eve-dark`. In the six dark palettes eve-dark
is near-black and that reads fine; the light palettes invert it to pure white,
so the same pair rendered white on a mid-amber fill. Measured against WCAG,
classic light came to 3.54:1, amarr 3.76 and gallente 4.43, all under the 4.5
floor for body text -- and classic light is the default. There is now an
`--eve-on-accent` token per theme, set to whichever of black or white actually
wins the contrast, applied to all 27 accent-filled surfaces rather than just the
one reported, since they all carried the same pair.

The fill was the other half of it. At full strength the accent is very bright
for an element the size of a button -- amarr dark measures 70% luminance --
and it had been called glaring twice. Primary buttons now use the dimmed accent,
which keeps the hue while cutting mean fill luminance across the twelve palettes
by 48%. That needs its own foreground token: six palettes flip between black and
white between the two fills, which is also why hover brightens by 5% rather than
going to the full accent -- in those six no single foreground clears AA against
both. Every theme now passes at rest and on hover, worst case 4.65.

### Fixed: the Today capital bar was four shades of the same colour

The four segments were one hue at 100/60/35/20% opacity, on the argument that
they are parts of a single quantity and semantic colour has to mean something.
At two pixels tall, 35% and 20% of the same amber are the same grey, and a
legend nobody can read is worse than a colour that slightly overstates its case.
They are now four distinct hues chosen along the axis the bar actually
describes -- idle, deployed, held, listed -- so wallet cash takes the warn tone
because idle capital is exactly what the verdict underneath complains about, and
stock already listed takes the profit tone as the closest thing to money. Muted
amber rather than full, which was called out as too bright, and the bar is
taller.

### Fixed: Today's paste price had no thousands separators

1237000 and 12370000 are the same shape at a glance, which is a real order at
ten times the price. The displayed price is now grouped. The clipboard is not:
EVE's price field rejects separators, so the two are deliberately different
strings, with the display derived from the clipboard digits rather than
reformatted from the number so they cannot disagree. Both directions are pinned
by tests.

### Fixed: the hold-or-cut verdict depended on cache state

`CalcRecoveryOutlook` fits a 180-day trend to decide whether an underwater order
is a dip worth waiting out. Its caller read the raw price cache, which holds 90
days -- but only on a hit: on a miss it fetched from ESI and got the full ~390.
So the same order could be told to hold or to cut depending on whether some
other scan had warmed the cache first, and nothing surfaced that it had
happened. It now always sees the full window.

### Under the hood

- **A year of prices is looked up, not stored.** ESI's history endpoint already
  serves ~390 days in one call and expires daily, so there was never a reason to
  keep the rows. They are reduced immediately to about a dozen derived figures
  and only those are cached -- 335 bytes measured against ~32 KB of rows. The raw
  cache stays capped at 90 days because the blueprint scanner holds every scanned
  type's series in memory at once, where a year would take a 5,000-blueprint scan
  from roughly 36 MB to 160 MB.
- **Today's refresh no longer queues on one connection.** The database is opened
  with a single connection, and the refresh fanned out seven mostly DB-bound
  sources concurrently, which buys nothing and only queues -- while the trade
  journal can hold that connection across an ESI round trip. The journal is now
  computed once up front and only ESI-bound work runs concurrently.
- **Seed the orderbook backtester from archived depth.** ESI never serves
  historical order books, so replay could only reach back to whenever recording
  was switched on. `POST /api/orderbook/import/fuzzwork` pulls snapshots from
  market.fuzzwork.co.uk, which has captured the whole game's book roughly every
  half hour since mid-2023, and feeds them through the existing recorder so they
  are indistinguishable from live captures apart from their source. Bounded to
  the types you already deal in, streamed rather than buffered, and polite to a
  service run for free: one file at a time, a dry run that states the transfer
  cost first, and a hard cap. It is not a price-history source -- the files are
  quotes with no record of what executed.
- Today's colours were four semantic hues used decoratively. The capital bar is
  now one hue at four weights running solid to faint as capital gets further from
  being spendable, so it reads as deployment rather than verdict.
- Reclaimed 4.7 GB: the database was 4.63 GB of which 4.56 GB was empty pages
  from market-history churn. Live data was 70 MB.

### Known limits

- Accumulate's buy candidates and Today's are drawn from saved scans, so their
  prices are as fresh as the last sweep.
- Only The Forge is backfilled by default; the Flipper and Regional Trade scans
  cross regions, so far-leg depth stays missing until each is imported.
- The station backtest models joining the front of the queue. It does not
  model waiting in one, so an item where you would sit behind millions of
  units still reports the trade -- with that queue depth alongside it.
- Row prose on Today and Accumulate is generated server-side in English; only the
  surrounding chrome is translated.
- Skillbooks have no notion of NPC seeding, so a "discount" on one can reflect a
  seeding change rather than a dip.

## v1.11.0 - 2026-09-11

Today stops being a dashboard and becomes a work order: one ranked queue over
trading, held stock, industry and PI, ranked on the realistic case rather than
the headline, with the price already on your clipboard.

### Today -> the work order

- **One ranked queue instead of a checklist.** Repricing, cancelling, new buy
  orders, listing stock you already hold, collecting finished jobs and
  restarting stalled colonies all land in one list, ordered by what each is
  worth per minute of your attention. A cut line marks where your twenty
  minutes run out and states what is below it, so carrying on is a decision
  rather than a wall of rows.
- Everything is normalised to **ISK over the next seven days**, computed twice:
  the median figure is displayed and the realistic-bad figure is what the queue
  is actually sorted on. Ranking on the median is how a tool ends up
  recommending a 10M opportunity in an illiquid item over a reliable 2M
  reprice.
- The conservative figure was already there and unused --
  `StationTrade.RealizableDailyProfit`, the station forecast's P80 band, and
  `OrderDeskOrder.FlowBasis` all say how much the optimistic number should be
  believed. Nothing here invents a haircut.
- **Repricing is priced correctly for the first time.** The order desk's
  `NetRelistGainISK` is always negative -- moving toward the top of the book
  concedes price on every remaining unit and then pays a broker fee on the
  change -- so it is the *cost* of repricing, not the reward. The value is the
  margin on the units repricing actually unlocks, less what it costs, which
  means an order already at the front of the queue is now correctly reported as
  not worth touching.
- **Only a buy cancel frees capital.** Cancelling a sell order returns stock to
  the hangar, not ISK to the wallet; valuing it as though it released ISK
  floated housekeeping to the top of the queue on money that never arrives.

### Risk and reward, on every row

- Every action carries a grade -- **proven / likely / unproven / avoid** -- built
  from evidence, strongest source first: realized P&L per item from the FIFO
  trade journal, then Trading Edge's reality ratio and `do_not_trade` verdict,
  then the forecast spread, then data completeness, then portfolio risk. Only
  proven and likely reach the queue.
- **Unknown is not zero.** A missing cost basis, an unreadable order book, no
  volume estimate or no price history makes the profit *unknown*, and those rows
  are graded unproven instead of appearing in the queue asserting a number.
- Rows the model held back are listed in a **Held back** panel with the reason
  spelled out -- "your last 14 sales of this lost 3.1M", "no cost basis, so the
  profit is unknown". A filter you cannot inspect is indistinguishable from a
  bug.
- Reward and risk are both on the face of every action: expected, realistic
  case, and the capital exposed if it goes wrong.
- **Quantity is capped by risk, not just capital** -- the smallest of a day of
  flow, a quarter of daily volume, your configured investment ceiling, free
  wallet ISK, the size your own trades have worked at, and portfolio
  concentration. The row names whichever bound applied, so the number is
  explained rather than asserted.

### Doing it, with almost no clicks

- **Run mode** puts one action in front of you with the price already on the
  clipboard. Enter opens the item's market window in the client and re-copies
  the price, Q swaps the clipboard to the quantity, Space marks it done and
  advances, S skips. Nothing is typed and nothing is chosen; prices arrive
  already snapped to EVE's 4-significant-digit grid.
- A refused clipboard is never reported as a successful one -- the panel says
  "click to copy" rather than claiming a price is ready to paste when it is not.
- **Location awareness.** Each action is tagged against where its character is
  docked; ones you can do without undocking lead, and anything elsewhere offers
  a one-click destination instead of leaving you to work out the route.
- Progress persists. Space records the mark, and a reload resumes where you left
  off. Marks are filtered by when they were made, so yesterday's work does not
  come back already crossed out.
- **Bulk hatches** where bulk is faster: every buy in the queue as a
  `Name<TAB>Qty` multibuy paste, and every reprice as a two-column list. Only
  advised rows are included -- a batch is one commitment with no per-row
  decision, so an unproven row in one would bypass the grading entirely.

### Where to put your ISK

- A capital bar showing free / buy orders / inventory / sell orders, with what
  idle ISK is costing you per day stated in ISK, and **return per day** -- the
  compounding rate -- as the headline figure. An unmeasured rate renders as "--"
  rather than 0.00%, which would read as a claim about performance.
- Allocation options quoted on one scale, return per day on the capital they
  need, so station flips, colonies and cash compare directly. Each carries its
  own grade, so a high-percentage option built on unproven rows cannot
  out-argue a modest one built on proven ones. Cash is always listed, at zero:
  it is the baseline the others are measured against.

### Under the hood

- New `GET /api/auth/today` reads a stored plan from one SQLite row, so the page
  paints before anything touches the network. `POST /api/auth/today/refresh`
  rebuilds it over NDJSON with per-source progress, and auto-fires once when the
  server reports the plan has aged past eight hours. A plan older than three
  days is withheld entirely -- a stale paste price is worse than none.
- Ranking and grading are pure Go in `internal/engine/today.go` and
  `today_risk.go`, driven by plain input structs, so the rules are table-tested
  rather than tangled with HTTP.
- The order desk, positions and PI planet payloads were extracted from their
  handlers into reusable builders; each handler is now parse, build, respond.
  Their existing tests are unchanged, which is the proof the extraction was
  behaviour-preserving.
- Deep links: Today's rows carry the tab and row they came from, and the Orders
  tab expands and scrolls to the order you arrived for.
- `POST /api/auth/today/refresh` needs a character and says so with a 401 before
  the stream opens. Once NDJSON headers are written the status is 200 whatever
  happens next, and a client cannot tell "log in" from "the plan failed".
- Migration v45 adds `today_plan` and `today_action_state`. The second is not a
  cache: alongside done/skip it records what the plan *promised* at the moment
  you acted, because the plan is replaced on the next refresh and that is the
  only chance to write it down.

### Known limits

- Buy candidates still come from your last saved Station Trade scan rather than
  a scan of Today's own, so their prices are as fresh as that scan.
- Row prose -- the headline, the reason, the evidence, the blockers -- is
  generated server-side in English. Only the chrome around it is translated.
- Timing is still the existing ETA in days. The order desk computes a
  day-of-week volume profile internally and does not yet publish it.

## v1.10.2 - 2026-09-11

The Trade Journal answers "what did that sale actually make me?" one row at a
time, sales tax and broker fees follow the skills you have trained rather than
the ones you had when the numbers were first imported, and an API response that
cannot be encoded says so instead of arriving empty.

### Journal -> Transactions (new view)

- A third view in the Trade Journal listing every matched sale in the window,
  newest first: date, item, source, unit buy and sell, units, total buy and
  sell, broker fee on each side, sales tax, margin and net profit. The raw
  Transactions tab under a character is a wallet dump with no notion of profit,
  which is why it told you nothing the in-game wallet does not.
- The engine already computed all of it. Every one of those columns was on the
  per-sale lot the matcher produces; the only thing missing was reach, because
  `/api/auth/journal/lots` refused to answer without a `type_id`, so those rows
  existed only inside one item's drawer. Widening that endpoint rather than
  adding a second one means a figure in the list and a figure in the drawer are
  the same matcher's answer by construction.
- Filter by item name and by minimum profit, sort on any column, page at 40 /
  100 / all, export the whole current sort to CSV. The minimum-profit filter is
  on absolute value: a 4M loss moved the needle as much as a 4M win.
- Build rows are priced on the same cost basis as flips (install + materials
  divided by produced quantity), so a manufactured sale and a bought-and-flipped
  sale are comparable in one column.
- An unmatched sell shows "--" for cost and margin, not 0%. A sale we cannot
  price is not a break-even sale, and rows with no value sort last in both
  directions rather than settling into the middle of a profit ranking.
- Margin is `net profit / cost`, the same ROI the item leaderboard shows for
  that item. Note this reads a few points below eve-tycoon, which divides by
  total spend including sell-side fees.

### Fixed: fees frozen at an old skill snapshot (8% at Accounting V)

- The Trade Journal charged 8.00% sales tax and 3.00% broker fee to a character
  with Accounting V and Broker Relations V trained, where the real rates are
  3.60% and 1.50%. The formula was right and never consulted: once both rates
  were stored in config, fee resolution returned them and stopped -- and the
  stored values were an "import fees from ESI" snapshot taken at a moment when
  the skill sheet came back empty.
- A stored rate that exactly matches what the skill formula produces at some
  level is now treated as a snapshot and recomputed live from your skills. A
  rate that matches no level -- a 2.5% citadel broker fee you typed in -- is a
  deliberate choice and still wins.
- An empty ESI skill sheet is now an error rather than "level 0 in everything",
  which is what let the bad snapshot be written in the first place.
- Assets -> Positions resolved its fees by a separate path that never saw
  skills; it now goes through the same resolver, so a position and a journal row
  cannot quote different fees for the same character.
### Fixed: illegible "invalid JSON" errors from the API

- `writeJSON` discarded the encoder's error. `json.Encoder` marshals into a
  buffer before it writes, so an unmarshalable payload — in practice a NaN or
  ±Inf `float64` out of a division — sent HTTP 200, `Content-Type:
  application/json` and **zero bytes**. The browser reported only a JSON parse
  error naming no endpoint, and nothing at all reached the server log. Both
  `writeJSON` and `writeJSONStatus` now encode into a buffer first and turn a
  failure into a logged 500 with a real message.
- Float query parameters written as `if f < min || f > max` accepted NaN, since
  every comparison against NaN is false and Go's `ParseFloat` accepts the
  literal `"NaN"`. Fixed in the order-disposition, journal-fee-override and
  journal-lots parsers, which then fed the NaN into the response.
- A 2xx whose body will not parse now raises an error naming the route and
  status instead of leaking a bare browser `SyntaxError`.

## v1.10.1 - 2026-09-11

A maintenance release on top of the interface release: the Trade Journal is
readable end to end, cumulative profit is drawn as a line rather than as bars,
the item leaderboard can hide rows that netted nothing, and two stalls that
made the app look hung are gone.

### Trade Journal

- The page scrolls. It was a fixed-height flex column in which only the inner
  panels could scroll, so tall content was squeezed instead of pushing the page
  down -- which is what clipped the leaderboard off the bottom of the screen.
- Cumulative profit is a line chart, with combined, trading and manufacturing
  overlaid on one set of axes by default and a Split toggle that puts them in
  three panels side by side. The choice is remembered. A bar chart draws each
  day as an independent quantity, which a running total is not; a reader
  comparing bar heights was comparing two totals that share every day but the
  last.
- Tooltips name the two numbers separately -- the day's profit and the running
  total -- so the same calendar day reading +129M on a 30-day chart and -55M on
  a 7-day one is legible as what it is: a profitable month containing a losing
  week, not a bug.
- Charts no longer overlap their own axis labels. The Y-axis ticks now sit in a
  gutter inside the chart instead of spanning the whole component and landing on
  the date row -- harmless at full width, unreadable once three charts sat side
  by side.
- Drawdown bars were drawn from `cumulative_pnl` while the scale came from
  `drawdown_pct`, so ISK values were rendered against a percentage axis. Both
  now read through one accessor.

### Item leaderboard

- New panel in Journal -> Analytics: winners and losers of the period side by
  side, ranked, with a rank number, an ISK/ROI switch and a TRADE / BUILD /
  T+B chip saying where each item's profit came from. It replaces a flat
  top-20 that showed one side at a time, so "what am I losing money on" was a
  mode switch away. ROI ranking sets aside rows with a cost basis under 1M ISK
  and says how many: a 900% return on a 40k flip is not a finding.
- New Hide flat toggle, on by default. Exact zeros were already excluded, but an
  item bought and sold at the same price still nets a few ISK of fee residue and
  renders as a bare "0"; rows under 1K ISK either way are now held back and
  counted in the footer rather than padding the board.
- Flat rows are counted before the ROI cost-basis floor, so the two footer
  counts describe disjoint sets and cannot double-count a row.

### Navigation

- Workspace rail order is now Today, Trade, Assets, Journal, Industry, Intel.
  Industry sat second, ahead of the two workspaces used far more often. Existing
  per-tab ordering preferences are untouched -- this is a workspace-level
  reorder.

### Fixed: nine-minute stalls during orderbook cleanup

- Cleanup batched by snapshot count, which hides an unbounded row count: a
  snapshot of a busy region carries ~100k level rows, and 100 snapshots once
  became 11.5M row deletes in a single transaction. That held the one SQLite
  connection for nine minutes -- every authenticated request queued behind it,
  the app looked hung -- and grew the WAL to 1.5GB. The deadline check could not
  help, because it sat between batches and was first consulted after the
  indivisible batch had finished.
- Deletes are now chunked by level rows (20k per transaction) with the snapshot
  row retired in the same transaction as its last chunk, so each commit is
  small, the deadline has a seam to take effect in, and a part-drained snapshot
  never leaves `level_count` over-reporting.

### Fixed: /debug/pprof answered with the SPA

- Profiler URLs fell through to the single-page-app fallback, so every request
  returned index.html with a 200 -- indistinguishable from working until you
  tried to read the dump. This is why the last stall had to be diagnosed from OS
  counters instead of a goroutine profile.

### Fixed: spurious "ESI unavailable" popup on server installs

- The full-screen "EVE Online servers are unavailable" overlay could appear on
  Docker/Unraid installs while ESI was perfectly healthy. Any failed
  `/api/status` request — a dropped LAN connection, a laptop waking from sleep —
  counted toward the ESI-down verdict, with no time window and no guard against
  overlapping polls. Once the status endpoint got slow, requests piled up and a
  single blip rejected the whole pile at once, tripping the threshold instantly.
- A failed request to the app's own backend is now reported as its own
  condition (a distinct status-bar state) instead of being blamed on CCP.
  Declaring ESI down needs both a failure streak and 15s of wall clock.
- `/api/status` is polled once for the whole app rather than once per consumer,
  never with two requests in flight, and with a request timeout.
- `esi.Client.HealthCheck` no longer holds its write lock across the ESI round
  trip, so concurrent `/api/status` requests can't serialize behind a network
  call. A rate-limited reply (420/429) counts as reachable — it proves the
  network path works — instead of blanking the UI.
- Health-probe failures are now logged and returned as `esi_error`, visible in
  the status bar tooltip and the overlay. This was the only ESI call in the
  codebase that failed silently, which is why the container logs showed nothing.
- File logging falls back to `$HOME` when the binary's own directory is
  read-only, so the distroless container writes a real logfile to the `/data`
  volume instead of warning `permission denied` and disabling file logs.

## v1.10.0 - 2026-09-10

The interface release. Navigation is a workspace rail instead of one long tab
bar, tables lead with the columns you decide on and put the rest in a row
drawer, eleven tools that were reachable only by clicking your character
portrait are now in the navigation, and the two profit-and-loss screens that
disagreed with each other are one screen that does not.

### Navigation

- Tabs are grouped into six workspaces on a left icon rail — Today, Trade,
  Industry, Assets, Journal, Intel — with the tabs inside the active workspace
  as a second row that only appears when there is more than one. Your saved tab
  order and hidden tabs still apply; the active workspace is derived from the
  active tab, so every existing shortcut and command-palette entry still works.
- **Tabs are no longer all mounted at once.** A tab's contents are built the
  first time you open it and torn down when you leave. Previously every tab was
  laid out on every frame with the inactive ones merely hidden, which in a real
  session measured 44,773 elements and left Chrome over two minutes to draw a
  single frame. A 100-row Station Trade scan now peaks at 1,610 elements and
  settles back to around 300; no workspace exceeds ~400. Industry is the one
  exception, kept alive so an unsaved plan draft survives navigation.
- New **Today** workspace, first on the rail and the landing screen on a cold
  start (a saved tab still wins). A status strip — capital in orders, open
  orders, needs reprice, needs cancel — then a numbered routine that ticks off
  as counts hit zero, a buy sheet of the top 25 candidates by realistic daily
  profit, and a sell sheet of your outbid sell orders with the price to paste.
  Existing orders come before new ones, because repricing earns more than a new
  order at a fraction of the broker fee. It reads your last scan rather than
  running its own, so the screen is instant.

### The character tools are in the navigation

- Nine tools that existed only behind a portrait click and a dialog tab strip
  are now workspace tabs: Orders, Transactions, Wallet, Industry Jobs, Planets,
  Risk, Optimizer, Trading Edge and PLEX. The tools themselves are unchanged —
  only where they live.
- The character dialog now holds what is actually about the character: Overview,
  add/remove/scope, Achievements and the security vault.
- Character scope and the shared character fetch moved above the workspace, so
  the dialog and all the promoted tabs share one request instead of refetching
  each time you open the dialog. The scope picker rides in the tab strip.

### Assets → Positions (new)

- A new tab answering one question: should I sell this today? Item, quantity,
  average cost, price now, unrealized, age — with a List action and a drawer for
  the underlying lots, target price, fee breakdown and manual edit/delete.
- Rows come from the FIFO open positions the trade journal already derives from
  real ESI transactions, plus hand-entered rows for stock the engine cannot see
  (loot, contract buys, corp transfers, anything older than the wallet window).
  A manual entry for a type that also has FIFO history stays a separate row
  rather than being averaged in, so cost bases stay honest.
- Unrealized is net of broker fee and sales tax on the sell side. A position is
  not in profit until it clears fees, and a gross figure in the one column you
  act on would be misleading.

### Tables

- Station Trade, Flipper, Regional Trade, Contracts and the order desk now lead
  with six decide-on-it columns and put everything else in a row drawer opened
  by clicking the row (20→6, 35→6, 16→6 and 11→6 respectively). Removing a
  column never removes its sort.
- Station Trade's filters are tabbed rather than one long stack.
- Industry lost a nav row: the Discover source picker no longer sits inside the
  scroll container it controls.
- The scanner shows real blueprint art. Blueprints do not serve the plain icon
  endpoint, so they used to render as blank cells.

### One accounting surface

- **The P&L tab is gone, folded into Trade Journal.** It was a second FIFO
  engine over the same transactions — one that could not see industry jobs, so
  an item you built and sold read there as a zero-cost windfall while the
  Journal priced it correctly. Its panels are the Journal's new **Analytics**
  view, reached from a Summary | Analytics switch, with a Trading /
  Manufacturing / Combined selector that drives every figure on the tab
  including Sharpe, drawdown and profit factor. A saved layout naming the old
  tab drops it silently; no migration needed.
- Every derived statistic — daily series, per-item, per-station, Sharpe,
  drawdown, Calmar, profit factor, expectancy — is now computed in exactly one
  place, so the two views cannot report different numbers for the same trades.
  A test asserts the two engines agree field for field.
- Manufactured goods now carry a real cost basis into P&L: install cost plus
  materials divided by runs, matched as a lot like any purchase.
- **Broker fee fix.** The Trade Journal charged a hardcoded 1% broker fee and
  never read your configured rate, so every journal figure understated an
  untrained broker fee by roughly two thirds. Rates now resolve from your
  config, else from the scope's Accounting and Broker Relations skill levels,
  else from defaults — and the tab states which of those it used, with a session
  override. **Your journal numbers will change if your configured broker fee is
  not 1%.**

### Orders

- The order desk absorbed the duplicate order screen from the character dialog,
  gaining order history and undercut status, plus the order-book price ladder in
  the row drawer (fetched once, lazily, the first time you open a row).
- Active / History sub-tabs. Order history was previously reachable only inside
  the dialog.

### PLEX

- PLEX is a real tab in the Assets workspace. It never needed a character — the
  whole dashboard is public market data, so the dialog was only hiding it.
- The arbitrage matrix is three tabs keyed off the path type — NES / Market /
  Spread — each stating its model and a viable count that excludes no-data paths
  from the denominator, so a failed fetch no longer reads as a dead market.
- **The spread table was one column out of register.** Its header declared five
  columns while its rows rendered six, so every spread number sat under the
  wrong label.
- **"NES Arbitrage" was mislabelled for one of its rows.** Buying a Skill
  Extractor off the market, extracting and selling the Injector involves no New
  Eden Store purchase at all, but was filed under the heading that says you must
  spend real money.
- Spread plays now read in market-making terms — Buy Order / Sell Order / Raw
  Spread — rather than "cost / revenue", which is the wrong frame for placing
  two orders. The unreachable second PLEX dashboard that had these ideas was
  deleted; the ideas moved here.

### Ivy AI local models

- Ivy AI can now run against a local OpenAI-compatible model server — Ollama,
  LM Studio, Unsloth Studio / vLLM, or any custom endpoint — instead of
  OpenRouter. With a local provider selected, no prompt or scan context leaves
  the machine.
- Added a provider picker, an editable base URL, and a "Refresh models" button
  that lists what the local server is actually serving (`POST
  /api/auth/station/ai/models`). The custom-model field still works as a
  fallback.
- The API key is now optional for local providers and OpenRouter-specific
  request details (attribution headers, `stream_options`) are no longer sent to
  them. Local requests get much longer timeouts to suit CPU inference.
- Base URLs are restricted to loopback, RFC1918/ULA and `host.docker.internal`,
  with every resolved address checked; link-local metadata addresses are
  refused. Local providers are disabled on hosted deployments unless
  `STATION_AI_ALLOW_LOCAL_PROVIDERS=1` is set.

## v1.6.6 - 2026-06-08

This release introduces the local security vault, expands encrypted storage for sensitive local data, and tightens desktop/web API boundaries.

### Security Vault and Local Privacy

- Added the Security Vault setup and unlock flow with standard machine-protected storage and optional private passphrase mode.
- Purged legacy plaintext EVE auth sessions during vault setup so new logins are stored through the selected vault.
- Encrypted EVE auth tokens, sensitive config secrets, paper trade notes/source, wallet journal text fields, industry project/job notes, cockpit payloads, current wallet balance, and current total SP.
- Migrated legacy plaintext private fields into vault-protected storage where possible, including old current wallet balance values.
- Added a profile encryption chip so the active vault mode is visible near the character name.

### App and API Hardening

- Added security vault API endpoints and passphrase unlock coverage.
- Restricted unsigned user-id headers to the desktop flavor, added state-changing request origin checks, body limits, and common security headers.
- Allowed packaged Wails desktop origins through the vault setup CORS/origin guard so production desktop users can choose a vault mode.
- Improved startup/security modal behavior so the loader no longer covers the vault popup and users can continue after vault setup without getting stuck behind a forced auth screen.

### Trading and Workflow Updates

- Added Trading Edge character popup wiring and related backend API support.
- Improved contract, station trading, cockpit, and station AI workflows with additional UI/API model support.

### Tests

- Added coverage for vault setup, private passphrase unlock, legacy plaintext migration, encrypted private fields, current wallet balance/SP privacy, origin checks, and related archive behavior.

## v1.6.5 - 2026-05-29

This is a maintenance release focused on stability fixes after v1.6.4.

### ESI and Private Structures

- Fixed an infinite player-structure name lookup loop when ESI returns `403 Forbidden` for private or inaccessible Upwell structures.
- Added negative caching for inaccessible structure lookups so the app does not retry the same forbidden structure repeatedly.
- Added global cooldown handling for ESI `420/429` structure-name rate limits to prevent request storms across many structure IDs.
- Limited concurrent player-structure name resolution in structure prefetch and system-structure discovery paths.
- Prefer EVERef structure names before authenticated ESI lookup when a public fallback name is already available.
- Applied the same structure lookup suppression to structure detail resolution used by private/corp structure selectors.

### Tests

- Added regression coverage for forbidden structure suppression, global rate-limit suppression, and EVERef fallback behavior.

## v1.6.4 - 2026-05-17

This release expands Eve Flipper into a configurable trading cockpit and adds several community-requested intelligence and diagnostics tools.

### Re-upload Note

- Re-uploaded the v1.6.4 release build on 2026-05-18 to include small bug fixes found after the initial release.
- Fixed light-mode shell styling where the app frame/header could stay black while the rest of the UI used the light palette.
- Fixed PI planet detail decoding when ESI returns route quantities as integer-valued decimals such as `20.0`.
- Included frontend security dependency patches for Vite and PostCSS.
- Migrated frontend tooling to Node.js `24+` and pnpm for more reproducible installs and CI builds.

### Cockpit Engine

- Added the Cockpit Interface settings panel behind the header gear button.
- Added persistent cockpit loadouts for navigation, density, visible panels, quick actions, columns, filters, and startup view.
- Added profile presets for Station Trader, Regional Hauler, Industry Builder, Ledger/Accountant, New Player, and Power User workflows.
- Added per-tab layout settings for Scanner, Regional Trade, Station Trading, Route Builder, Industry, Ledger, and related tools.
- Added import/export support for cockpit profiles as JSON.
- Added shareable cockpit packs and a remote JSON community layout gallery.
- Added built-in workspace templates as local fallback when the remote gallery is unavailable.
- Added role-aware cockpit bindings so different characters can switch to different workspaces.
- Added context/adaptive cockpit hints and quick action configuration.
- Added a compact command palette for fast navigation and common actions.

### Item Intelligence

- Added an Item Intelligence modal with item search, market depth context, history signal, owned stock, active orders, and personal trading context.
- Added reusable item intelligence links from trading tables and top-level navigation.
- Added item-level diagnostics to connect market data with personal assets, orders, and journal history.

### Regional Trade Diagnostics

- Added Regional Trade diagnostic mode for checking rejected or negative opportunities.
- Added clearer visibility into market data status, source/destination prices, margin, and filter rejection reasons.
- Improved nullsec/private-structure troubleshooting by making missing or weak destination data easier to identify.

### Ledger, Watchlist, and Character Data

- Added graph tooltips and clearer date range display for Ledger capital/cashflow/P&L charts.
- Added PI planets tab in the character popup with ESI-backed planet data and MVP production/profit context.
- Added reusable tax profile editor as a shared source for fee/tax configuration across modules.
- Improved Watchlist alert trigger handling and UI flow.

### Industry and Structures

- Improved custom/private structure resolution for Industry where ESI/ACL data is available.
- Added industry structure awareness hooks for corporation/private station workflows.
- Added additional SDE and ESI support for PI and industry-oriented item metadata.

### UI and UX

- Moved PLEX+ out of the main navigation and into the character/profile popup as secondary information.
- Added wider/fullscreen modal support for large workflows.
- Improved light-mode contrast for warning/info states.
- Standardized tabs, filters, and action layout across major workflows.
- Fixed multiple cockpit/layout overflow cases in the header, settings panels, profile presets, workspace gallery, and station trading table tools.

## v1.6.3 - 2026-05-15

This release focuses on wallet history reliability, route responsiveness, DOTLAN navigation, achievement expansion, and removing legacy desktop code.

### Wallet Archive and Ledger Reliability

- Added local wallet transaction and journal archive storage.
- Added incremental wallet sync so future rows are preserved locally once seen.
- Added archive fallback when live ESI wallet calls fail or return rate limit errors.
- Added archive coverage metadata including live rows, archived rows, coverage days, and last sync information.
- Improved Ledger graph clarity so fixed date ticks are not mistaken for missing history.

### Route and DOTLAN

- Added DOTLAN route opening support from route workflows.
- Added route history counters for DOTLAN/navigation-related achievement tracking.
- Changed hauling gank-risk scoring to capped best-effort work with timeouts and partial results so slow zKillboard responses do not block route scans.
- Added tests for route risk timeout behavior.

### Achievements

- Added advanced ledger, audit, DOTLAN, archive, and discipline achievements.
- Added new achievement glyph assets and localized EN/RU achievement text.
- Added classified/hidden achievement handling for unrevealed achievements.

### Backtest and Mission Control

- Improved Paper Backtest result diagnostics and historical snapshot replay handling.
- Improved Mission Control expected-vs-actual and journal integration details.
- Added refinements to station and route execution wording around fill assumptions and quantity constraints.

### Cleanup

- Removed the legacy Tauri shell and vendored Tauri/Rust desktop files.
- Kept the Wails desktop path as the supported desktop runtime.
- Disabled wiki RAG autostart in API tests to keep CI cleanup stable.

## v1.6.2 - 2026-05-09

This release turns the new execution workflow into a full decision-support layer: plan the trade, record it, reconcile the result, and track progress through achievements.

### Mission Control

- Added Trade Execution Autopilot / Mission Control for scanner, route, and station-trading rows.
- Added depth-aware executable quantity, gross spread, net per-unit math, fees/taxes, worst-case PnL, and quantity-reduction diagnostics.
- Added capital constraints including max ISK per trade, wallet reserve, and max item exposure.
- Added station-trading order variants for fast fill, safer spread, and max ISK/hour.
- Added route execution planning with ship profile, cargo capacity, trips, execution minutes, safety delay, and ISK/hour modes.
- Added one-click journal trade creation from execution plans.

### EveLedger and Paper Backtest

- Added EveLedger-style wallet/cashflow dashboard with income/outgoing views, journal categories, trading PnL separation, inventory mark-to-market, and capital curves.
- Improved Paper Backtest diagnostics beyond PnL, including fill assumptions, open MTM controls, instant-flip simulation, and recorded orderbook snapshot replay when local data exists.
- Added clearer expected-vs-actual reconciliation data for planned trades.

### Achievements

- Added the achievement system with persistent SQLite progress, unlock state, seen state, and event tracking.
- Added achievement library inside the character popup with categories, rarity, progress bars, locked/classified states, and EN/RU localization.
- Added animated achievement unlock toasts and reusable badge/icon components.
- Added achievement events for scans, Mission Control, journal creation, reconcile, backtests, route checks, and industry analysis.

### Fixed

- Fixed a Wails desktop startup collision where an already-running local backend on `127.0.0.1:13370` could make a release build talk to the wrong process and display `dev`.
- Wails desktop builds now use a relative API base and proxy API calls through the Wails asset server to the backend instance started by the current desktop process.
- Desktop backend startup now binds the listener before readiness checks, preserving `13370` when available and falling back to a free local port instead of accepting another process as ready.
- Fixed concurrent achievement unlock writes that could return SQLite `database is locked` during bursty UI event tracking.
- Fixed Station Trading empty-state text so it no longer looks like a scan is running before the user starts one.

## v1.6.1 - 2026-05-04

This release focuses on making Eve Flipper less optimistic on paper and more useful for real execution decisions.

### Market Scanning

- Fixed inflated profit reporting after depth and slippage calculations.
- Added stricter handling for partial or broken ESI data so bad pages are less likely to create false opportunities.
- Added execution-aware liquidity, fill-rate, fill-time, and confidence signals.
- Improved target-market restriction handling between frontend and backend.
- Added character-aware enrichment from active orders and assets in trading views.

### Route Trading

- Reworked route execution math toward deeper VWAP-style liquidity instead of only top-of-book pricing.
- Added route execution estimates for cargo trips, travel time, safety delay, ISK/hour, and route mode sorting.
- Added hauling and gank-risk signals including route danger, recent kills, and hot-zone warnings.
- Added courier/collateral risk fields for hauling-oriented route evaluation.

### Paper Backtest and Trade Journal

- Added the Paper Backtest popup with configurable hold/instant flip modes, entry cadence, volume limits, price assumptions, fees, ROI filters, and chart output.
- Added instant-flip simulation for repeated buy-haul-sell opportunities with cooldown control.
- Added orderbook snapshot storage, coverage reporting, cleanup/stats, and recorded snapshot replay support.
- Added Paper/Live Trade Journal foundation with manual entries, scanner-row drafts, live ESI drafts, reconciliation, and suggested status patches.

### Portfolio, Wallet, and Risk

- Improved realized PnL matching so unmatched sells are not treated as zero-cost profit in strict API mode.
- Added portfolio optimizer support for wallet balance, active orders, assets, exposure, and runtime warnings.
- Added wallet/cashflow dashboard foundations for income, outgoing, inventory mark-to-market, and category views.
- Fixed empty transaction handling so P&L shows an empty state instead of an error when ESI returns no transactions.

### Industry

- Improved industry analysis with depth-aware material buying and clearer sell modes.
- Added reaction and invention-oriented analysis inputs.
- Added character-aware industry coverage for owned materials and blueprints.
- Added industry project execution planning, task/job status controls, material rebalancing, blueprint sync, and coverage-aware ledger draft generation.
- Added active industry job sync from ESI into the character industry workflow.

### Updates and Release Safety

- Auto-update now requires SHA256 checksum verification before replacing the local binary.
- GitHub release workflow now publishes `SHA256SUMS.txt` for release assets.
- Added tests for checksum selection and parsing.

### Known Limits

- Historical orderbook replay only becomes meaningful after enough local snapshots have been recorded. ESI does not provide old orderbook depth retroactively.
- Route execution planning now includes core time/risk/cargo fields, but full ship-specific navigation remains an area for future tuning.
