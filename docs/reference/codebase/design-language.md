# Design language

How Minke looks and behaves on screen: the rules, the values, and which part to use. The screens were designed as prototypes in Callum's separate `minke-design` repository; this page is what the code follows.

## Principles

1. **Quiet by default.** Every control that is always visible has to earn its place. What a row can do appears when it is pointed at or focused.
2. **One bright button.** At most one filled button competes for attention, and it is the next step. Everything else is outlined or plain. When the sidebar shows the window that has the step, the strip's button turns outlined.
3. **Color means something.** The interface itself stays close to one hue. Amber, green, and red are kept for state.
4. **Words over icons.** State is said in a short sentence, such as "Committed, not pushed", not in a badge or a pipeline.
5. **Say which sandbox.** A session always shows whether it runs in a container, in a VM, or on this computer without one.

## Color

There are six palettes, picked in Settings under General and remembered on this computer. `frontend/src/styles/tokens.css` names every color and holds Umber, the default. `frontend/src/styles/palettes.css` holds the others.

| Palette | Idea |
| --- | --- |
| Umber | Warm brown-black, with a cream button |
| Deep water | Blue-black, with a sea-glass button |
| Graphite | No tint. Only state has color |
| Krill | Plum-black, with a coral button |
| Fog | Light and cool, with a blue button |
| Countershade | A near-white page beside a slate navbar |

![The same session in each of the six palettes](../../images/palettes.png)

Use the names, never a value, and look at a change in Fog and Countershade too: in a light palette `--strong` is black, and Countershade gives the navbar colors of its own through its `rail` class. A new color needs a token in every palette, and a reason. To add a palette, add it to `palettes.css` and to the list in `frontend/src/state/theme.svelte.ts`.

| For | Tokens |
| --- | --- |
| Surfaces, from the back | `--bg` page, `--rail` navbar, `--bar` top bar, `--strip`, `--field` message box, `--bubble` the person's messages |
| Surfaces that float | `--popover` menus and search, `--dialog`, `--shadow`, `--backdrop` behind dialogs |
| Rows | `--hover` pointed at, `--selected` current, `--active` highlighted inside a popover |
| Text, from the strongest | `--strong` the wordmark, `--text`, `--soft` secondary, `--muted` labels and facts, `--faint` placeholders |
| Lines | `--line` between regions, `--field-line` and `--input-line` around fields, `--outline` around outlined buttons |
| Needs the person | `--needs` and the other `--needs-*` tokens |
| Changes | `--add`, `--del` |
| Problems | `--error` for text, `--danger` and `--danger-text` for a button that destroys something |
| Focus, and code | `--accent`, `--code` |
| Parts of code: comments and where links lead, strings, keywords, values | `--muted`, `--code`, `--syntax-word`, `--syntax-value`. Headings in Markdown are bold. Names, types, and operators that are not words have the color of the text |
| What programs color in a terminal, and the nodes of a Mermaid diagram | The 16 `--ansi-*` tokens: one set for the dark palettes, one for Fog and Countershade. A diagram uses six hues, as an edge and as a tint behind its text |

Amber is only for a session that waits for the person. Never use it for a warning or decoration.

## Type

The system font, `--sans`, and `--mono` for code, commands, and paths.

| Size | Weight | For |
| --- | --- | --- |
| 28px | 600 | The name on the new-session screen. Nothing else is this large |
| 15px | 600 | Dialog titles, headings in settings |
| 14px | 400 | The conversation and the message box |
| 13px | 400, or 550 for a title | Everything around them: navbar, bars, menus, the strip |
| 12 to 12.5px | 400 | Facts, hints, group headings |

Numbers that change or line up use `font-variant-numeric: tabular-nums`. Write in sentence case. Say what happened and what to do next, in plain words.

## Space and shape

| What | Value |
| --- | --- |
| Navbar width | 228px |
| Sidebar width | 480px at first, at least 360px. The conversation keeps 440px |
| Top bar height | 48px, and 40px for the tabs of a lower pane |
| Conversation width | 720px, `--column`, with `--pad` on both sides |
| Row in a menu | 29px high |
| Buttons | 20px high in the strip and in Branch, 26px in the other windows, 30px in dialogs, 34px in an approval |
| Icon button | 28px square, 16px icon |
| Corners | 5 to 7px for rows and buttons, 9px for popovers, 10px for bubbles, 12px for dialogs, 14px for the message box |

Regions are told apart by a small step in background and a 1px line. Only things that float have a shadow.

## State and motion

| State | Navbar | Strip above the message box |
| --- | --- | --- |
| Needs the person | A still amber dot, a bold name, and an amber line that says why | An approval turns the strip amber |
| Working, setting up | A pulsing neutral dot | The same dot, the time so far, and Stop |
| Merged | A check | Archive |
| Being deleted | A pulsing neutral dot, "Deleting". An amber dot, "Not deleted yet", when it needs the person | No chat and no strip: a page says how far it is, or what is wrong |
| A paused rebase | An amber dot, "Rebase paused" | How many files conflict, with Ask Claude to resolve, or Continue rebase |
| New feedback | An amber dot, and how much there is | The same, with View feedback |
| Stopped | No mark | The state in words, with the next step if there is one |
| Something to do on the branch | No mark | What has changed, or how many commits wait, with the next step: Commit, Push, Create review, Open on GitHub, Bring it in, or Ask Claude to fix |
| Idle | No mark | No strip |

- The strip floats over the end of the conversation and takes no room, so nothing moves when it appears, grows, or goes away. The conversation ends above a strip of one line, and scrolls further when the strip is taller.
- In the sidebar, a green dot is a sandbox that runs and a ring is one that does not. The words beside it say which.
- Work in progress is a pulsing dot, never a spinner.
- Transitions are 0.12s and only turn chevrons. All motion stops when the system asks for reduced motion.

## Errors

An error of one session is in its chat. An error that concerns every session is a popup.

| | In the chat, `ErrorEntry` | Popup, `IssuePopup` |
| --- | --- | --- |
| For | Busy servers, a crash, a sandbox or CLI that does not start, a conversation that is too long, a message that was not delivered | A usage limit, a missing sign-in, no connection |
| Place | Where it happened, above messages sent since | The top right corner, on every screen |
| Ends | When it is solved. An error that Claude Code recorded leaves one gray line | When it is solved or closed |

- An error has a title, a sentence, and one filled button named after what it does. **Details** shows the original output, if there is any worth reading.
- The strip then says only "Stopped", without a button.
- The navbar row turns amber and says why in a few words.
- Trying again by itself is not an error yet: a pulsing dot, a countdown, and nothing to press but Stop in the strip.
- One cause makes one popup, however many sessions it stops. Each of their chats has a gray line. If the popup is closed, its button moves into those chats.
- A message sent meanwhile waits, and says so.

A [deletion](../projects/projects.md#deletion) that needs the person has the same entry on a page of its own, with a button for each way out. The first one is filled, and **Delete anyway** has the look of a button that destroys something.

The words are in `frontend/src/state/session-error.ts`, and in `deletion.ts` beside it.

## Parts

Anything that opens, closes, or takes the arrow keys is built on [Bits UI](https://bits-ui.com), which handles focus, the keyboard, and screen readers and brings no look of its own. Use what is there before you add to it:

| Need | Use |
| --- | --- |
| A button | `Button`: `primary`, `second` (outlined), `plain`, `danger`. `IconButton` always takes a label |
| An icon | `Icon`: drawn on a 16px grid with a 1.5px line, in the text's color |
| Pick one, with search | `SearchSelect` |
| Pick one from a few | `Select` |
| A menu of actions or settings | Bits UI's `DropdownMenu` |
| Something on or off that changes at once | Bits UI's `Switch`, with the class `switch` |
| A small panel | Bits UI's `Popover` |
| How full the context is | `ContextUsage`, in `features/composer/`: a ring that stays neutral however full it is, and opens what fills it. A new session has none |
| A dialog | Bits UI's `Dialog`, or `AlertDialog` before something is destroyed |
| Search over the window | Bits UI's `Command` in a `Dialog` |
| A section that folds | Bits UI's `Collapsible` |
| A line that resizes what is beside it | `Divider`: drag it, use the arrow keys, or double-click to reset |
| Copy a value | `CopyButton` |
| One tool call on a line | `CallRow`, in `features/sidebar/`, for the chat and Activity |
| Text with `code` in it, line counts, a status dot | `Inline`, `Counts`, `Dot` |

The named components are in `frontend/src/components/ui/`. Bits UI often renders its elements at the end of the page, out of reach of a component's own styles. So the shared looks are classes in `frontend/src/styles/bits.css`: `popover`, `item`, `group`, `separator`, `overlay`, `dialog`, `trigger`, and `search-field`. Pass one as `class`, and use `style` only for a size.

To put a Bits UI behavior on one of our own components, use its `child` snippet:

```svelte
<DropdownMenu.Trigger>
  {#snippet child({ props })}
    <IconButton {...props} icon="more" label="Session actions" />
  {/snippet}
</DropdownMenu.Trigger>
```

## The sidebar

It sits right of the conversation, and each session keeps its own windows. Its width is shared by all of them. When the window is too narrow for both, the sidebar covers the conversation.

| Window | Shows |
| --- | --- |
| Changes | The diff of the whole branch, of what is not committed, or of one commit |
| Activity | Every [tool call](#tool-calls) in the session, one in full at a time |
| Files | The worktree as a tree. A [file](../projects/files.md) opens in a window of its own and follows the disk. In the sample data, marks show where it changed. Pictures have Fit and Full size, and arrows to the others in the chat. Attached files have windows too |
| Branch | Uncommitted work and commits, above and below what is on origin, with what sends them at the bottom |
| Terminal | A [shell](../sandboxes/terminal.md) in the sandbox, with links to the servers there |
| Code review | Checks, reviews, and comments to pick and send to Claude. The host's page is one button away |
| Environment | Whether the sandbox runs, where the worktree or project folder is, its servers, and facts that fold |

- A window is open at most once, and opening it again brings it to the front. Terminals are the exception: each time opens another.
- Tabs can be dragged to a new place, or to the lower half to split the sidebar in two.
- A step that needs a message opens Branch from the strip, with what to do next focused: Commit, Create review, and the first push of several commits. Push, Force push, Bring it in, and Ask Claude to fix happen at once.
- Branch says what a push does to origin before its button is pressed. One row is open at a time.
- Dragging in Branch always has a button or an item in the commit's ⋯ menu that does the same. While dragging, every target is outlined and says what a drop does. Near a row's edge, a line shows where the commit goes.
- After an action in Branch, the focus goes to the next button, or stays with the commit that moved.
- **Say "code review", not "pull request".** The host's own name appears only where a button leads there. A new action must not merge.
- A window starts with a 36px bar that names what it shows. Its actions sit in that bar or in one at the bottom.
- On a tab, the arrow keys move between tabs, Alt with an arrow key moves the tab, and Delete closes it.
- Tab belongs to the shell in a terminal. Ctrl+Shift+Tab leaves it for its tab.
- Closing a terminal's tab ends its shell, without a question.
- Closing the last tab closes the sidebar. Opened again, it offers every window.

## Tool calls

The chat says what Claude did, and Activity shows how. The words for both are in `frontend/src/state/calls.ts`.

In the chat, calls with no text between them are one group:

- A group is closed at first, and is one line: what was changed, then what was looked at, then what ran, and how long it took. A call that runs has its own line below, also while the group is closed. It keeps the line when it ends, until another call, text, or a note such as "Claude was interrupted." follows, so that quick calls do not move the chat. An error that is still open and a message that waits do not count. Calls that ran at the same time lose their lines together.
- The time of a group shows once Claude has stopped or gone on to something else.
- An open group has a line for each call: a verb, what it acts on, how it went, and how long it took if that was a second or more. After 20 calls, a button shows the rest.
- A failure is red while it stands. When the same command has worked later in the group, it is gray and says "1 failed, then passed".
- A command of several lines goes by its description, because its first line says little.
- A time is left out when a person was asked first, because it would include the wait.
- Pressing a line opens Activity at that call. The line stays where it was, and is marked while Activity shows its call.

Activity shows one call in full: a command with its output, an edit as a diff, a read as the file, and a subagent as its task, its own calls, and its answer. **Raw** shows exactly what was sent and returned.

- The bar says which call it is. Pressing that lists every call. When the sidebar covers the chat, the list always shows.
- Finding looks in whole inputs and outputs, also of calls that are not loaded. It lists those that are, and looks again when a call ends. When long outputs could not be searched, it says so.
- Stepping back from the first call loads earlier messages until there is a call to show.
- A subagent in the background shows what it has said last, and has no time.
- Pressing a call in the chat ends a filter or search that would hide it.
- A failed command starts at the end of its output, where the reason is.
- The heading of a group leads back to it in the chat.

| Key | Does |
| --- | --- |
| Left, Right | The call before or after, from anywhere in Activity but the search field. The chat follows |
| Up, Down | The same, in the list and the search field |
| Enter, Shift and Enter | The next or previous call that was found, in the search field |

## Keyboard and screen readers

- Everything works from the keyboard. Focus is a 2px `--accent` outline, set once in `frontend/src/styles/global.css`. Drop it only on a text field whose caret already shows the focus.
- Focus returns to what opened a menu or dialog. In the chat it returns to the message box after a button in the strip.
- Color never carries a state alone: a mark also has words, in a `sr` class if they are not visible.
- A problem with a field is text under it, linked with `aria-describedby`, and the field has `aria-invalid`.

## Verification

The end-to-end tests in `frontend/e2e/` find everything by role and name, which holds the labels in place, and use the menus and dialogs from the keyboard and pointer. `make lint-web` fails on accessibility problems Svelte can see. A unit test checks that every palette sets every color. Nothing checks how colors look, sizes, contrast, or a real screen reader: compare a `make shot` with this page.
