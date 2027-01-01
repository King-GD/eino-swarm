# Using zwai

This is the day-to-day guide. The [README](../README.md) is the entry and the
worked example. Keys and defaults are in [CONFIG](CONFIG.md), commands in
[CLI](CLI.md), the phone app in [mobile/README](../mobile/README.md), and
behavior boundaries in [FEATURES](FEATURES.md) and [CONTRACTS](CONTRACTS.md).

## Live calls

Opening a call refreshes the available models. When a model goes offline, the next refresh removes it from the list. If no models remain, the call button disappears.

For phone calls, see [phone tools and permissions](../mobile/README.md#live-calls).
The phone uses its own web settings and asks you to approve each request.

Starting a desktop or web call shares the selected account’s instructions,
your personal instructions and the current project’s saved instructions with
the call model. If they exceed 4,096 UTF-8 bytes in total, shorten them first.
Chat history stays with the main agent.

When **Tools available** appears, ask for a task by voice or type it in the
call. The model receives the names, descriptions and parameters of compatible
tools. Check the proposed tool and exact arguments before choosing **Allow
once**. This permits the operation and shares its result with the voice model,
including any private content the tool returns. **Decline** skips the operation.
The first approved request in a new chat creates its workspace. Tool calls do
not start a text conversation turn. Hanging up stops sharing results and
requests cancellation. Check any side effects before trying again.

**Tools unavailable** means this call has no compatible tools. Voice and text
still work. You can use the regular conversation separately.

Choose **Live call** beside the composer. Select an available source or model
if offered. If device names are hidden, choose **Show microphones** and
allow access. This local check closes the microphone as soon as it reads
the list. It sends no audio. Pick a microphone, then press **Start call**
and allow access if prompted. Speak naturally
while the model responds. To stop the current answer, speak over it or press
**Interrupt**. **Mute** keeps playback on.

To interrupt a reply on desktop or web, start speaking or click **Interrupt**.
The app filters speaker echo and checks for speech on your device, including
the gap between the first words on screen and the first sound. A reply marked
**Interrupted** has stopped and will not play later. You can
interrupt even when the model does not provide a transcript. Calls do not
send audio to a separate transcription service.

Desktop and web calls occupy the current conversation column. The orb follows
the theme and responds to microphone and playback levels. Choose **Show text**
to move it above the call input. Replies appear on the left. Typed messages
and any transcripts of your speech supplied by the call appear on the right.
Some models provide only reply captions. Voice input settings still select
the microphone. Calls never start a separate transcription request.
Choose **Hide text** to hide the last 32 temporary lines. They clear on
hangup. Type in the call input and press Enter to message the live model
without editing the chat draft. Open **Microphone and camera** in the toolbar
to change devices.

On desktop and web, **Microphone** starts with your voice input preference.
Choose a different microphone or **Camera input** before or during a call.
Switching applies to this call only and keeps mute on if you muted the call.
Camera selection alone leaves video off. If the saved microphone is missing,
choose another device or **System default** to enable **Start call**.
If a newly opened microphone gives no signal for five seconds, check
the selected device or use an external microphone with a closed laptop.

**Camera** and **Share screen** start separately. After you select a display
or window, the model receives a sampled image about once a second. When both
are on, the preview shows the screen on the left and the camera on the right.
Hide private information before sharing. Use the same controls to stop each
source, or **End call** to release both and the microphone. **Minimize** keeps
the call running. The floating control reopens or ends it.

Calls have their own context. They do not send your chat history, run tools or
save captions in the thread. If the button is absent, check that this signed-in
device has an available live model. If video access is denied, voice remains
available. Screen sharing needs the system picker on supported Macs or display
capture support in the browser. For mobile, see the [phone guide](../mobile/README.md#live-calls).

## Optional AI features

Open **Settings → Models → Optional AI features**. Each feature has its own
switch. Use **Settings → Models → Functional models** to choose models for
**Conversation title**, **Input prediction**, **Context compression** and
**Translation**. These choices remain visible when a feature is off.

When signed in, personal chats use the Gateway for these four functions by
default. This can send the opening message, recent exchanges, older context
for compression and rolling summaries or selected text to the Gateway.
Choose a local model for any of these functions to keep its input on your device. **Use default** restores the current
Gateway assignment without changing your main chat model.

Automatic naming starts enabled. Next-input suggestions, selection translation,
Voice input and Read aloud start off on a new install. The work graph starts
enabled. The manager records findings and to-do updates during normal work.
Supported file and Web receipts from new turns are also added automatically.
For explicit backfill, choose **Replay into the graph** or **Enrich from text**.
A disabled feature keeps its saved model choice. If a selected service is
unavailable, the feature can be configured when that service is ready.

## Voice input and read aloud

In **Settings → Models**, turn on **Voice input** or **Read aloud**. Enabling a
direction expands its settings in place; **Hide settings** collapses them and
leaves the direction on. Open **Advanced settings** for recording format,
timeouts or client limits.
**Needs configuration** appears only after the switch is saved and the service
still cannot run; it does not flash while the change is being saved.

In **Read aloud**, set the Chinese and English voices independently. A personal
service accepts its voice IDs, and an editable Gateway model shows its list of
available voices. Use the test text field to hear either choice. A language with
no saved choice uses the default voice.

In LOCAL mode, choose a signed-in account role, personal service or custom
OpenAI-compatible endpoint and turn on the direction you want. Try recording
or playback in Settings to check the selected service.

For a compatible service with editable audio format, choose **PCM (streaming
playback)**. Desktop/Web and direct phone requests start playing
as audio arrives. MP3/WAV keep complete-segment playback for compatibility.
The encrypted PC-local phone route downloads a completed segment, including PCM;
it does not provide live synthesis streaming.

The microphone appears beside Send only when recognition is enabled and ready.
Choose an input device in the Voice input section of Settings. The microphone
picker can ask for permission to show device names. **System default**
follows the operating system's current input. When a saved microphone is missing,
Settings shows **System default** and new recordings fall back to that input.
The saved microphone can be used again when it returns. Choose **System default**
in the menu to clear that preference.

On PC, click to record, click again to finish, or press Escape to cancel.
On the phone, tap to open the recording panel and choose Finish or Cancel.
Recognition inserts editable text; it never sends the message. If you edited
the draft meanwhile, the recognized text is appended without replacing your work.

Read aloud sits beside Copy under a completed answer. It skips code blocks and
diagram source, plays long prose in order, and stops on another click. Recording
and playback release their resources when you cancel, leave the conversation,
change source, or background the phone.

A paired phone uses the selected PC's voice configuration while that PC is online
and ready. Gateway audio uses the phone's own login on the same Gateway. Losing
the PC stops capture/playback and returns Account mode to the waiting screen.
LOCAL direct Chat has independent voice settings in its personal model services.

## The window

The left rail switches between **Projects** (the default), **Conversations**
and **Scheduled**. Projects holds project folders and pinned project topics.
Conversations holds standalone threads, with its own **Pinned** section.
Scheduled keeps that same Conversations list in the sidebar while showing the
task table.
Launch and reload show the home page and select no conversation. Restart
leaves the rail where you left it. The saved language and palette take effect
when settings arrive. The Projects sidebar shows its empty hint once the
project list has loaded and has no entries.

**New conversation** opens a draft. Use its row below the sidebar brand, the collapsed
rail, the command palette or `⌘N` / `Ctrl+N`. Use the button on a project row
for a draft in that project. Each project and the home screen keep separate
drafts. Reopen the same draft after a refresh to resume with your text, files,
images, model and thinking level. The first Send creates one conversation
and its working directory. Earlier untitled conversations remain available.

The composer’s model, tools and thinking menus open over the draft next to the toolbar button, one at a time. Select a model or thinking level to close the menu. Tool switches stay open for additional changes. Press Escape to dismiss.

On the home screen, choose a suggested task to fill the composer, or type your own. The FOFA home composer has a gradient search rim and a magnifier send button. Other palettes keep their own composer and arrow send button. The inspector starts folded on home. It stays folded in a newly created empty conversation and opens beside the first turn on wide windows. Opening or closing it by hand takes precedence in that conversation; another conversation follows these rules again. On compact windows, the title-bar control opens it over the conversation. Its title-bar toggle still works in either view. During a turn the live activity sits beside the conversation, and a completed turn ends with a check mark and its local completion time.

The transcript is the middle. Once you have sent two messages, a tick cluster
on its left edge lists your own turns; click one to pin that send at the top.
A long conversation packs the ticks into a minimap. Auto-follow unpins so a
live stream does not yank you back to the bottom. Opening another conversation
lands at its latest message. Each request while scrolling up reaches the
previous user input or manager answer, including another answer in the same
turn. New tokens while you are reading light a jump-to-latest control.

Finished turns show their elapsed duration and local completion time when
recorded. In user view, each time a turn ends, its reasoning, tool calls and
intermediate replies collapse under the elapsed-time row. Expanding that row
keeps thinking and cloud-tool batches in the order they ran. The final answer
stays visible. This also applies when you inspect a failed turn and continue
it to completion. If a successful turn has no elapsed-time toggle, its
completion row shows the duration. Developer view also shows it there.
The latest message's work is already available when you expand it. Find in
conversation can reveal loaded tool names and thinking text. Hidden background
calls do not take the first match. A failed image tool keeps an expandable
error row; a successful call does not add a duplicate row. Find also locates
question titles and text in the form above the composer while you are waiting
to answer, then in the conversation along with the submitted answer. Open an
older fold to fetch its deferred details, including in developer view. Find can
then match the loaded details.
Click a worker in Agents to read its own log. A late memory-review notice stays
at its event position. The final answer keeps its file list and, for a long
answer, the control to return to its start.

A ring on the composer shows how full the last manager prompt is. Hover it
for the compact count against this model's window, plus this-turn billed
in/out. The numbers come from the endpoint. Until a window is set, the arc
still grows and the label stays a count.

Drag the conversation list or the right panel to resize them. Conversations
and projects sort by last update; drag a row to pin a custom order. On the
desktop window, drag the title bar to move it; double-click to zoom or
restore, like Finder.

**Task panels** appears in the inspector when a panel is collecting or has
published results. Choose **Close panel instance** to remove the selected
instance from this conversation, including after restart. A running source
for that instance is interrupted while the conversation continues. Hiding the
inspector keeps its panels available.

Saved EASM portraits remain available in **Task panels** as read-only views.
The graphs and tables show the data already saved in the conversation.

**Settings → Tools → Task panel plugins** controls the shared enable switch
and the state and update byte limits. Select **Save panel settings** when
you change these values. See [Task panels](TASK_PANELS.md) for source settings.

On the Mac, an independent native controller checks actual painted pixels.
A window that stays one flat colour counts as not painted. It tries one
reload, then replaces the window on the same engine if needed.
Background work continues, and the restored window returns to its conversation
and saved draft. Repeated failures stop with a native error. A system WebKit
fault can still occur after a successful recovery. Diagnostics are in
[desktop recovery](API.md#desktop-recovery-diagnostics).

## Backups

In **Settings → Backup**, choose **Back up all data** or select a project
and choose **Back up this project**. Check the counts when the copy finishes
or when you preview the file. Named pipes, sockets, device nodes and symbolic
links stay on the source machine. The archive cannot recreate them. If a
restore would replace a directory containing special files that cannot be
copied for rollback, it stops before replacing that data.

If you see a permission error on a workspace file, you can leave the file
in place and enable **Skip workspace files without read permission** for
this backup. This is off by default. Check the count on completion and
choose **View omitted paths** in the preview before restoring. The missing
files cannot be recovered from this archive. The option resets after a
successful backup. A directory that cannot be listed, a missing file or a
read failure after opening a file still stops the backup.

For large backups, use the desktop save dialog or the [CLI](CLI.md#zwai-backup-and-zwai-restore)
to choose a drive with enough room. Keep space on the system drive for a
database snapshot. Restore also needs temporary space for extracted files
and a rollback copy of the data being replaced. Browser uploads are limited
to 64 GiB.

Ordinary backups keep format 1. A backup with more than 100,000 entries,
more than 64 GiB uncompressed, Unix names containing a colon or backslash,
or omitted unreadable files uses format 2. Open it with a version that supports format 2 on a system
that supports the original filenames. Use **Preview a backup** before
replacing local data.

## Export and share

Open a saved conversation and choose **Export & share** in the header. You can
also open the conversation's **More** menu in the sidebar. Check the messages
to include. Turn off **Include title** to omit the title from the document,
the suggested filename and the shared snapshot. **Clear all** is useful when
you only want to send the answer. A new, unsent draft has no saved messages.

The preview uses the saved user and assistant text, including earlier history
and edited follow-ups. It excludes attachments, reasoning, tool calls, worker
logs and unsent drafts. A message can itself contain sensitive text, quoted
material, paths, links or keys. Read the selected text before sending it.
If the conversation changes, reload the preview and make a new selection.

### Save a local file

- **Export PDF** creates a searchable, paginated PDF with an embedded font.
  Characters outside the font, including some emoji, appear as Unicode codes.
  For more than 1,000 pages, select fewer messages or choose Markdown.
- **Export Markdown** keeps the message source, including code fences and
  links. Check your Markdown viewer's settings before loading external media.

Both work without a gateway account. The desktop app asks where to save the
file. In Web, the browser handles the download. Neither action creates a link.
The files are for reading and are separate from restorable backups.

### Give someone a read-only link

1. Sign in from the account menu using a gateway that supports conversation sharing.
2. Choose **Share link**. Check the gateway, account, selected text and title.
   Choose 1 day (the default), 7 days or 30 days.
3. Check the consent box and choose **Create link**. Only this action uploads
   the selected text. Copy the full link, including the part after `#`. The
   read code is shown once.
4. The recipient can open the link in a browser, including on a phone, without
   signing in. Anyone with the link can read, copy and forward this snapshot.
   New messages and later edits do not appear.

Use **Account → Manage links** or **Export & share → Manage links** to revoke
a link. Revocation and expiry block future reads. They cannot erase copies or
text already displayed on another device. Deleting the local conversation or
going offline leaves the snapshot available until expiry or revocation. If a
creation response is lost, check the active list first. Revoke an unwanted or
lost link before making a new one.

Each account can have 20 active links. Select fewer messages if a snapshot
exceeds 10,000 messages or the 2 MiB request limit. A missing or unsupported
gateway leaves local file export available.

## First launch and Settings

Open **Settings** (⌘,) — a full-page sheet that starts on **General**, with
sections in the left rail. On the desktop window, **Back to app** sits below
the traffic lights. Edits write themselves; **Back to app** flushes the last
keystroke. A failed Settings save, Phone pairing, model discovery, or project
save is a dismissible toast, not a red line under a heading you have scrolled
past. A refused project directory stays under that field.

Change the interface language in **Settings → General** or the app menu at the
bottom of the icon rail. Agents still answer in the language you
are using. Theme is System / Light / Dark, then **Color theme** ZWAI (default)
or FOFA. That same menu flips light / dark, conversation width, and developer
view, and it shows the build version plus which other shells are open. Hover
over a shortened version to see the full value. You can still select and copy it. Font
and size are **Settings → General**. Size scales the conversation; the chrome
stays the same.

**Settings → Personality** is how you want the manager to work with you. A
project's instruction is the business context; when the two conflict, the
project wins.

A new install requires gateway sign-in. On the FOFA desktop welcome screen,
choose **Sign in** and finish in your browser. The FOFA palette shows a
globe on both the welcome and waiting screens. FOFA One omits the globe.
**Reopen browser** becomes available when the sign-in link is ready.
Use it to continue the same request if the browser did not open. You can
choose **Cancel sign-in** even while the link is being prepared. After
sign-in, both buttons are disabled and the workspace opens automatically.
If the app cannot read the sign-in status, it keeps the current screen and
disables the controls until the status is available again.
If the gateway rejects this computer’s saved sign-in, the welcome screen
offers **Sign in** again. Choose it to request authorization in your browser.
If the app cannot confirm what happened when you started or cancelled
sign-in, choose **Sign in** again. The app can resume a pending request
and checks for access before starting another one.

An ordinary gateway account shows model settings and permits personal
providers; a managed third-party account hides all
model selection and uses its gateway preset. If the gateway sends a conflicting
profile during refresh, the account becomes unavailable until it supplies a
valid response. There is no normal mode switch.
The existing triple-click on the account portrait is a debug entry to LOCAL and
back: it asks first, naming the mode it would switch to. **Cancel**, or closing
the dialog, leaves the current mode untouched. In LOCAL, the model menu on the
right side of the composer changes the model for the next turn. A running
conversation keeps its current model. Switching waits for a model request that
has already started, and for backup, restore or restart.
It preserves login and personal settings. A refusal says to wait and does not
stop the conversation.
See [Configuration](CONFIG.md).

**Settings → Models → Functional models** selects conversation, title, compression,
translation, embedding, recognition, spoken-answer, OCR and image-generation
models. The image picker lists authorized image models from configurable gateway
sources. The decisions role is a
background call and is not listed. Unchanged gateway
roles follow updated server defaults. An explicit choice stays until **Use default**
removes it. In LOCAL the menu groups models you can already use: the signed-in
gateway, an authorized third-party catalog, and providers configured on this
computer. A group appears only when that source has a model for the function.

In local mode, **Settings → Models** also edits base URL, API key, discovery
and the default. The switch on a provider row shows that endpoint in the composer; off hides it
from the model list without dropping a conversation that already uses it.
Hiding the default moves new conversations to an endpoint that is still
listed. You can turn off the last personal provider when your account offers
a chat model. If you later sign out, enable a provider in Settings → Models
to start a new conversation. The composer picker groups models by provider
and refreshes only enabled endpoints. To check an endpoint while it is off,
open its settings and click **Discover models**. A
thinking-level menu applies from the next turn. It offers the explicit levels
advertised for the selected model. With an older or undeclared model catalog,
**Thinking off (unverified)** is still available and asks that same model to
answer without reasoning. If the endpoint rejects that request, returns
reasoning text or reports nonzero reasoning tokens, the turn reports an
error. **Default thinking** uses the configured default when the route can
accept it and otherwise uses the model's own default.

When a new catalog or model selection excludes a saved level, the composer
keeps the draft and asks you to select an available level or model before
sending. A retry of an already failed turn retains that turn's model and
effort. To send its message with a new choice, use edit and resend. A thought
that is still streaming is not cut off by the request timeout.

Open **Settings → Swarm → Model request timeouts** to adjust how long this
computer waits for a model. **First-byte timeout** controls the wait for the
response to start. **Stream idle timeout** controls how long an open response
may go without sending data. Zero uses the provider setting or the default
of 30 seconds for first byte and 300 seconds for stream idle. The **Sub-agent
timeout** below sets a separate total lifetime. Each timeout error opens its
matching field. After editing, return to the conversation and click **Retry**.

On macOS desktop, a LAN endpoint needs Local Network permission.
The window is not Terminal; `curl` working does not mean zwai can dial.

Conversation search includes keyword matches. A changed conversation may
briefly disappear from keyword results during indexing. If indexing fails,
reopening the store retries the update. To also rank by meaning, select
an **Embedding model** under **Settings → Models → Functional models** or use
the applicable Gateway preset. This model powers ⌘K, paired-phone search and
background indexing. Switching a conversation to a personal model leaves its
embedding configuration in Settings in effect.

New conversations follow your current conversation binding or default source.
When LOCAL follows the account source, it starts with the original Gateway
catalog if it can answer, then an available account preset or your personal
provider. Open **Settings → Models → Functional models → Conversation** to
choose a specific default. **Use default** restores the default source.

A managed third-party gateway supplies its own models and capabilities. Model
settings and the composer model menu stay hidden, including for a saved legacy
“All models” preference. Existing personal selections remain saved for LOCAL;
while managed, conversations and auxiliary requests use the gateway preset.

## Composer

The composer saves text, quotations, original files and pasted images together
in the local engine database, per conversation or new-conversation project.
Normal loading and saving stay quiet. Only a failed save or restore, a
conflict, or an uncertain send shows draft guidance. Only an acknowledged save
is durable. Sending retains the snapshot until the server accepts it; an
uncertain result keeps the draft and is never sent again automatically.
Resolve a conflicting window explicitly. Leaving a saved idle draft releases
its attachment previews; returning restores the original files.

`/goal` and `/plan` accept text only. A draft with attachments or quotations
stays intact and shows an error until those items are sent separately or
removed. Draft text and quotes share a 1 MiB limit. Up to 32 attachments share
256 MiB. Vision input is at most eight images, 8 MiB each.

Use **+ → Add files** to open the file chooser or **+ → Tools** to show
tool switches. The tool pane opens beside its menu entry when the area is
clear of toolbar controls. Otherwise it replaces the add menu, leaves the
composer toolbar reachable, and offers a Back button. The pane puts the built-in catalog
in one group and each enabled MCP connection in its own group. A group
heading folds its tools. Built-in tools start open; each MCP connection
starts folded. A filter box matches a tool title, a tool name, or a
connection name, and opens the groups that match. Each compact switch stays
clear of the scrollbar. Arrow keys, Home and End move between the visible
switches. The tool name and description sit behind an information
icon; they appear when the pointer is over that icon. Opening this menu
closes the thinking-level menu, and opening the thinking-level menu closes
this one. A tool that is on by default starts on;
Python and screenshot stay off until you turn them on. A remote tool starts
on. Turning one off saves immediately and does not disable the server. The
next model request omits that built-in tool, or leaves that remote name out
of `list_tools` and refuses `call_tool`, including a turn that is already
running. Turning a built-in tool this turn already had back on brings it back
on the next request. A built-in tool or server that was off when the turn
started is added when the next turn builds its tools. A call that still
arrives after the switch returns `tool_switched_off` and does not run.

**Tool settings** waits for pending switch writes before opening **Settings → Tools**.
In the Chinese interface, built-in tool groups, titles, and descriptions
appear in Chinese. Settings search matches the translated text and tool IDs
such as `read`. MCP tool names and descriptions come from their servers.

After a visible reply, up to three suggested next messages appear as chips
under the latest idle answer. When the answer ends with a list of next steps
or a choice between actions, look for those options first, in the order
offered. Other suggestions can fill the remaining places.
Click a chip to dispatch a slash command or send
a queued follow-up without overwriting an unsent draft; a lost acknowledgement
preserves an uncertain draft in the composer. Older answers do not show chips,
and the row disappears once you carry on or press Escape. A skeleton holds the
place while suggestions are being generated. The first suggestion also becomes
the placeholder of an empty input: the input grows to show a wrapped
suggestion, up to the same height limit as a typed draft. Tab inserts it into
the draft. Enter sends the draft. Suggestions cannot replace a draft with
even a single space, a quote, or an attachment.
Clicking a suggestion during planning keeps the planning restriction
while the draft is saved. If planning ends first, the refused suggestion
stays editable. Return to planning and send it from the composer.
Enable **Suggest a next step** under **Settings → Models → Optional AI
features**.

Paste a screenshot into the box. It lands as a thumbnail you can remove before
sending. The conversation model receives the original image and caption as
visual input, including when a queued message starts its turn. Dragging images
onto the box creates thumbnails. Other files become workspace attachments.
The paperclip adds workspace files, including images. All pending items wrap
inside the input box in selection order. Remove any item with its × button.
Uploading a file again keeps both copies. The Files panel shows the saved
name, including any suffix added to avoid a collision. If a group upload
fails, check Uploads for files that finished before retrying.
A photo whose drop reports a generic binary type, or only a
`png` / `jpg` / `gif` / `webp` name, is still
a thumb. The server checks the type and decodes the first frame. Each image
can contain up to 33,554,432 pixels. If a saved image is missing or a new
image's bytes have changed, history keeps the caption. Attach the image again
before resending an edit that relied on the unavailable original.

Click a sent image, or focus it and press Enter or Space, to open it over the
conversation. Escape, the backdrop, or Close returns to the thumbnail.
Choose **Extract text** in that preview to run the configured OCR model on
the selected image. The recognized text can be selected and copied from the
preview. Closing it cancels the extraction and keeps any running task going.

To extract text into the conversation, attach one to eight images and enter
`/ocr`. You can paste, drop or use the paperclip. Remove other files and quotes.
Only images attached to this message participate. The result shows each page
in selection order. **Copy text** joins the nonempty pages with a blank line.
A page with no detected text has its own label.

Add an instruction after `/ocr` to run it once on the combined text. The
conversation model receives the instruction and the recognition result.
It receives no original image from this command, including in later turns.
An incomplete page may show a fragment. **Copy text** skips that page and
processing waits for the whole batch. Retry to finish missing pages.
If access is denied, check your permissions before retrying. No further
images in the batch are sent after that refusal.
If processing fails, you can ask about the saved text in your next message
or retry the processing step without repeating recognition.
Stop cancels outstanding work. An interrupted request never restarts on its own.

The command remains visible without a model. Check **Settings → Functional
models → Image text recognition** or your account permissions. Attach an image
without the command to ask a visual question as usual.

Hover a user bubble or a finished answer to see the event time. Copy takes
the text. Edit opens the bubble in place. Sending keeps that bubble, clears
everything below it, and starts again at that position.

A conversation, project, provider, workspace file, skill, or queued message
asks before it deletes. Cancel leaves it. A chip on the composer that has not
been sent yet drops immediately.

Select text in the transcript, a sub-agent's log, or the terminal and **Add
to chat**. It works while a turn is streaming. On desktop, the selection
appears inline at the cursor. Without a chosen cursor position, the first
quotation precedes an existing draft. Text before the first quotation is the
overall request. Write a question after each quotation. Shift+Enter adds a
line and Enter sends the whole message. Hover over a truncated quotation
to read it. Backspace or the hover button removes one quotation. When a
previous quotation remains, the removed quotation's question moves to the
overall request. Undo restores both. Side chat keeps one quotation separately
from its required question. Selecting another replaces only the quotation.

Dictation inserts text in the question where you started recording.
Each `<selected_text>` can carry an immediately following
`<selected_text_note>` alongside any overall `<user_request>`.
On paired phones, **Add to chat** keeps the original inline quote editor.
Sent desktop comments are displayed alongside their quotations and preserved
when the overall request is edited. If a
snippet or comment mentions those tags, they stay escaped inside that block
when you reopen or edit the message. Terminal selections
include their source tab, conversation or project, initial directory and
shell, and they go into the current composer even when the terminal belongs
to another conversation. Only selected text is included. The initial directory
is where the shell started, not a claim about its directory after `cd` or
`ssh`. Quotes are saved with the draft.

When spoken output is enabled and ready, the same menu offers **Read aloud**.
It chooses a voice from the main language of the whole selection, regardless
of the interface language, and leaves the quote actions in place. Closing the
menu, changing the selection, leaving the conversation, or hiding the page
stops that reading.

Turn on **Translation** in **Settings → Models → Optional AI features**.
In an open conversation, highlight text and choose **Translate**.

When signed in, a chat using a personal provider sends the selection and
nearby text to the Gateway translation model by default. To keep translation
local, choose your local model in **Functional models → Translation**. **Use default** follows
the latest Gateway assignment. When signed out with no saved
translator, translation follows the conversation model. Chats using a Gateway catalog
keep that catalog's translation policy.

- In the English interface, select Chinese to get a natural English translation.
  A Chinese sentence can include English names and commands.
- In either interface, select English and choose **Translate** or **翻译**.
  The menu shows the Chinese translation as it arrives. The full translation
  comes first, followed by a short English explanation. Words include the
  base form and part of speech. A word or expression may get a bilingual
  example when it helps explain the usage.

Choosing **Translate** also sends the translation model up to 240 characters on
each side of the highlight from the same paragraph. Terminal selections and
preformatted commands or logs send only the selected text. Read aloud and
Add to chat do not receive the extra text. Results use the full width of the
selection menu and scroll when needed. Translation starts no conversation
turn. Switching languages or changing the selection clears the old result.
The offline app echoes the selection.

If translation fails, the menu shows the reason when available. A first-byte
timeout means the service did not start its reply within the displayed wait.
A non-streaming model may still be generating the answer. Increase the
model’s first-byte timeout or choose a faster model. Translation has a
separate 60-second total limit. Select **Translate** again to retry.

### Generate an image in chat

Ask for an image in an interactive conversation to let the Agent call the
image tool. To send the description directly, enter `/image` followed by your
description. The command takes text only and requires an idle, writable
conversation and an authorized gateway image model. The command generates a
single image. For separate images, use an ordinary message and describe each
one. The Agent can make up to eight distinct attempts per turn. Each request
can incur a separate charge. Each card displays a waiting animation until
the gateway returns a complete image. Open the image at full size or save its original pixels. Finished
images remain in the conversation when it is reopened. If an interruption leaves
the result unconfirmed, send a new request when you want to generate again.

## One turn

Enter sends. While a turn is running, Enter queues a follow-up for after this
one finishes. The live turn's own words are not queued. An IME confirmation
is not a send. Whitespace does not count as something to send. The corner
button is Stop while a turn is running and the box is empty, and Send once
the box has text, a quote, a file, or an image.

The queued row is refresh-safe. A post-turn session briefing or memory review
does not hold the next start. An ordinary error or a failed scheduled check
also starts the next queued message and keeps the failed result. Stop,
cancellation, and an engine restart keep the queue waiting. Paired phones use
the PC queue. Click a waiting row to pull it into the composer; Enter queues
that draft at the back. **Steer** on that row, or ⌘Enter, injects into the
current turn at the next model boundary. It does not kill an in-flight tool.
The Web client can remove a waiting copy when an ordinary message with the
same text starts a turn. Messages restricted to planning, messages with
attachments and entries of unknown scope stay in the queue. A concurrent
edit keeps the newer version. After Stop, Steer on a leftover
row starts that text as the next turn. Repeated Steer clicks while that
request is pending send it once. If the row has already left the queue, the
app refreshes it and does not send the old text again.
If someone edits the row before a send or removal reaches the computer,
review the new text before choosing again. **Clear queue** applies to
the entries and versions shown when you opened the confirmation.
Later edits and additions stay in the queue. On the paired phone, sending,
inserting and removing check the selected version too. Update both clients.
If the PC cannot check the version, the phone leaves the message in place.

Messages queued or edited during planning stay in the queue when you
leave planning. This also applies to older entries whose original mode
is unknown. Automatic delivery pauses at the first such entry. Return
to planning and select **Steer** to use it with read-only tools.
Moving the message into the composer for editing keeps this restriction.
If another window updates it while you edit, the newer queued version
stays in place. Check the conversation and queue before sending a saved
copy whose removal could not be confirmed. To send
a new execution request, remove the entry and submit the new request.
Approving a plan only approves its reviewed content.
The computer remembers planning when you press Send, including during
attachment uploads. If planning ends before the message arrives, a
refusal leaves the draft editable. Refreshing or editing it, even down
to an empty text box, keeps the restriction. Select **Return to planning**
to reenter planning, then review and send. **Delete draft** removes the
saved input and lets you start a separate request in the current mode.
Previously saved drafts without a recorded restriction cannot recover it.
If the connection fails and the outcome is unknown, check the conversation
before continuing to edit. A file uploaded before refusal can already be
in the workspace even when no turn started.
If you open an earlier message for editing in planning, leaving planning
does not convert the edit into an execution request. On a refusal the
original conversation and queued messages stay in place. Return to planning
to send the retained edit. Cancel the edit to discard it.

On a paired phone, sending from a planning screen and resending an edit
opened there both require planning on the PC. If the PC has left planning,
a refused message stays in the composer. Editing it or opening the agent
list does not turn it into an execution request. Return to planning on the
PC to send it, or choose **Discard draft** to start over. This phone draft
lasts only while the conversation is open.
Update both devices to protect a change during upload. If the PC
does not support this check, the phone asks you to update it.
Editing an unread message under the working line also keeps its original
planning restriction. Stopping the turn and leaving planning do not remove
it. When the message may already have been read, check the conversation
before deciding whether to send your copy.

If a planning answer finishes before the manager reads your inserted
message, it gets the next planning turn ahead of other queued requests.
If you already left planning, it waits in the queue instead.

Unread steering sits under the working line. **Interrupt** aborts the current
manager tool so those nudges land now; workers stay up. The pencil pulls one
bubble into the composer and retracts it. **Delete** retracts one bubble so
the model never sees it. **Stop** cancels the whole turn. Escape never stops
it. Escape closes the active preview, find bar, or other local overlay.

The PC and phone Agents panels list unfinished workers under **Stopped**,
separate from successful or failed workers. Reopening keeps that state even
when a cancellation receipt arrives after cleanup. Cleanup alone never means
a task completed. Explicitly resuming a worker can run it again.

When the latest human turn offers **Retry** on desktop or web, it continues from
the context stored at that failure, including tool results already recorded.
Once the retry starts, the old error, interruption notices, automatic retry
messages and model waits disappear from that turn. Trace keeps the events.
Retry stays
disabled while Settings is open or the conversation is busy.
A retry must stay in the mode where the request started. If you leave a
failed plan, return to planning before retrying it. The original failure
remains available when a change of mode prevents a retry.

If an approved implementation fails, its approval cannot be reused by
**Retry**. Check any work already done, reopen planning, and confirm the
remaining work with **Implement**.

If a safety check blocks a request or stops a response while it streams,
chat shows one notice, even when you reopen the conversation.
You can adjust the request or ask something else. The failed turn has no
**Retry** action, and Trace retains the original model call error.

If the manager hits its tool-round limit, the transcript asks whether to add
another slice. **Manager tool rounds** opens Settings → Swarm on that field.
The continuation already offered keeps its size; the next pause uses the
saved limit. A paired phone shows the same prompt with **Continue** and
**Stop**, and names that computer setting. Reopening restores the paused
controls. A refused action keeps the prompt and its error. Update both the
phone and the PC to use these controls.

If a service refuses answer verification with HTTP 403 or explicitly filters
the response, the app keeps the draft private and stops retrying that draft.
When no sub-agent needs to be retained, the turn ends with the same shield
safety notice used for blocked model requests, keeping HTTP 403 and
verification details in Trace. If a sub-agent is still pending, the pause card
uses the same shield icon and safety wording with **Continue** and **Stop**,
without round counts or a settings link. Temporary failures still retry
automatically.

### Asking you, and side chat

When a preference would waste work if guessed, the manager pauses with a
numbered question (`ask_user`). The card says **Your answer needed**, the
title bar says **Your turn**, and the sidebar swaps the working pulse for a
pinging question mark. The manager puts its recommended option first, marks
it **(Recommended)** and gives a short reason. Pick a row, then Submit.
Questions render Markdown. Choices and their descriptions support inline
formatting. A link inside a choice is plain text so clicking anywhere on the
row selects the choice. Submit sends the original label. Other opens a box.
The same turn continues after the answer. Workers cannot ask. While a card is waiting,
Enter in the composer is Other, not a follow-up. On a paired phone, a rejected
submission shows the PC error and keeps the selected option or Other text.
Options whose IDs are omitted still appear, including after you reopen the
conversation. If the engine restores a question that still needs an answer,
the form reopens for that wait.

On desktop and web, submitting an answer replaces the waiting message with
a read-only card. Each question appears above your selected option or the
text you typed. The card stays visible when the manager resumes, when you
collapse the work, and when you reopen the conversation.

**Side chat** is separate from the turn. Open it from the conversation header,
enter `/side` or `/side <question>`, or select text and choose **Ask in side
chat**. A selection within a saved message brings its message into context,
even when the message is older than the recent preview. The panel reads the
task's recent record, including tool and worker findings, plus the project's
notes and recorded skills. It can search that
task and open a recorded skill. Replies render Markdown as they stream and
in the panel's history. Questions and quotes stay in plain text.
Drag the panel's left edge to resize it. Its model
picker can follow the task model or use another one. Press Tab from the
question field to show the **Read-only** hint. Escape dismisses the hint
and keeps your draft, quote and history. Press Escape again to close the
panel. Each conversation keeps one side chat. Closing the panel hides it;
opening it again, or returning to that conversation, restores the same
questions and answers. Reloading the app also restores the saved exchanges.
Side chat does not write into the turn, the transcript, the notes, the
skills, or the schedule.

### How workers are used

The manager uses sub-agents when they would save time or improve quality, and
reassesses that as the task develops. You do not have to request delegation.
One worker can provide an independent review or a second approach even when
the manager must wait for it. Work without a useful delegation benefit stays
on the manager. There is no target worker count. Your explicit constraints
and the configured concurrency cap still apply. Past that cap, `spawn_agent`
and `resume_agent` refuse and start nothing. The manager waits for one to
finish, then resumes that worker or starts the next piece.

A new worker that needs this conversation so far is spawned with
`fork_context`. That supplies historical conversation evidence. It does not
copy the manager's system role or personal preferences. A later task for the
same role stays on that agent — new description, same `agent_id` — whether it
is still running or already finished. `resume_agent` targets a specific
leftover sibling. The Agents tab lists every worker this conversation started.
Open one to read the system prompt it was given. The roster shows that
`agent_id`, the same string `resume_agent` takes. The log opens at the latest
line. Continuing a goal or scheduled check, compacting, retrying a model call,
or restarting retains those IDs and their current states. Finished workers
stay stopped and can still be inspected or explicitly resumed. The manager
receives that history as runtime state. It does not count the old roster as
workers created by the new turn. Use that turn's Trace to check actual
creation and resume activity.

When the manager is waiting for a worker's result, worker activity remains
visible in the Agents tab. A new result or a message to the manager can wake
the original turn without periodic model calls to ask whether the worker is
still running. Use **Stop** to cancel the turn.

An ordinary turn without an executable goal or a next conversation wake must
collect each worker's current result with `wait_agents`, or explicitly discard
that work with `close_agent`, before it can complete. A finished worker still
needs collection. A wait timeout is not enough. If the manager ends early, the
engine withholds that answer and lets it correct once in the same turn. A
repeated early ending retains the original workers and shows why collection
is waiting. Once per turn, if every pending worker was still running, their
completion can automatically resume collection. The manager must still receive
the actual results. Other collection pauses require **Continue** or **Stop**
while the turn is still running, including when the folded transcript does not
itself say the turn is running. Continue grants one further attempt. Stop
cancels them. Until that turn becomes idle, the card says the turn is still
closing; the stopped sentence appears once it is idle. Restart preserves the
wait identities and the consumed allowance. The turn's Trace records
`workers_uncollected`.

Invalid delegation calls do not create workers. Within one manager reply,
repeated spawn argument errors are reported once per error with their rejected
count. The manager can supply both role and task and continue. See
[the lifecycle tools](LIBRARY.md).

Sub-agents appear as they spawn, with live status and their own transcript. A
failed row offers **View failure reason**. A recorded overall runtime limit
links to **Settings → Swarm → Sub-agent timeout**. An exact output-budget
failure links to **Max completion tokens**. A recorded worker iteration limit
links to **Sub-agent tool rounds**. An identified provider stream-idle timeout
opens **Settings → Models**. Saving a limit does not resume the stopped
worker. A worker still running when a parent-turn error arrives keeps that
error as its stopping reason, marked as a parent error, unless the engine
explicitly retained its independent ownership after a failed scheduled check.
Generic deadline or cancellation errors do not suggest a timeout setting.

The response area shows a spinning "working…" as soon as the turn starts.
Server progress then updates it with a ticking elapsed time and how many
sub-agents are running. **Sub-agents at once** in Settings → Swarm takes
effect immediately. One task runs at most that many sub-agents at once.
Lowering it stops the workers that took a slot last and leaves the earlier
ones running. A stopped worker needs a free slot before it can resume.
Workers already queued start when a slot opens.

While the model is reasoning, both user view and developer view stream the
thought open in a ten-line viewport that follows new tokens. Click the row to
hide it while it is still running. When the thought finishes or a later tool
step appears, it collapses smoothly to **Thought** unless you have scrolled up
or are hovering inside the thought body to read it (moving the pointer away or
scrolling back to the bottom resumes auto-collapse; reduced motion switches
immediately). Chat Completions accepts both `reasoning_content` and newer
`reasoning` fields. No field-name setting is needed. **User view** (the
default) shows live thoughts, local and cloud tools, and sub-agent progress
directly on one chronological timeline without a separate outer activity header.
While the turn runs, prose can appear between work rows. The view follows new
output smoothly. Scroll up to read a running process and keep its steps open
through completion. Return to the bottom or choose **Jump to latest**
(**查看最新** in Chinese user view) to resume following. A new message you send
also resumes following. Completed steps fold under a single elapsed-time row
that you can expand to read intermediate thoughts, tool calls, and replies.
Switch to developer view
in Settings → General or the app menu.

A background worker can keep generating while the manager ends a scheduled
check. Its growing thought or answer updates the same row, including after
reload. Independent model outputs remain separate. The transcript and Agents
detail retain the cause and recovery state of each interrupted model output.
Its old thought stops saying **Thinking**. A resumed worker keeps its original
identity and can continue running. A recovery notice means generation resumed,
not that the task succeeded. Engine handoff, cancellation, output limits, and
model failures remain distinct. An unrecorded process-exit cause is shown as
unknown. The same evidence is in Trace after reload. See the
[cancellation investigation](diagnostics/issue88-cancellation-evidence.md)
for how to distinguish engine handoff and failed-check cleanup from provider
timeouts.

### Tools in the transcript

File read/write/edit, web search and fetch come from
[eino-tools](https://github.com/LubyRuffy/eino-tools). Agents use `exec` to run
commands, list directories and search files. The transcript shows the
command or query. A failed `exec` is a red error. A running `exec` stays one
line; open the row to watch the stream. A `\r` overwrites the current line.
The output box follows the tail; wheel-up unpins. The body does not stay open
after the command returns unless you opened it. Opening an `exec` row wraps
the full command. Opening a `read` paints the file from its suffix. An `edit`
or `write` stays collapsed; open the row for a highlighted diff. A huge write
is clipped in that view. The collapsed row still shows the path and the real
`+N` or `+N −M`.

A `skill_manage patch` row shows added and deleted line counts. Click it to
compare the original text with its replacement. The same diff remains after
reload, and a failed patch keeps its error beside the attempted change.

Agents are told which OS, shell, and date they are on. On a Windows computer,
`exec` uses Windows PowerShell without a profile or console window. No Bash
installation is needed. Use PowerShell syntax, or `cmd.exe /c` for commands
built into Command Prompt. The command runs in the foreground. When it exits
or you stop it, its child processes are stopped too.

### Answers

Your messages and mid-turn instructions render Markdown. Quoted passages
keep their literal text. Copy and Edit use the original message text.

Streamed tokens are folded into one event every few milliseconds. Answers
render as markdown as they arrive. A fenced block with a language tag is
highlighted and has a copy control, including paired and direct phone
conversations. Unknown or empty language tags stay plain. `$…$`, `$$…$$`, and
`math` fences paint as formulas. A GFM table stays inside the column. A
markdown URL opens in a new browser tab (`zwai web`) or the system browser
(`zwai desktop`). A desktop window has no address bar, so if the browser fails
to open, the error notice shows the address so you can copy it into your browser.
A workspace-relative file path in a finished answer opens that file in the same
preview as the Files tab.
A path written from the task
working directory is found under `work/` when that is where the file is.
When more than one file has that name, the preview lists those paths and
opens the one you choose.

A `mermaid` fence renders a diagram in desktop and Web conversations, tool
output, and Markdown file previews. Incomplete live fences, invalid diagrams,
diagrams that require external image or CSS resources, and diagrams whose
rendered SVG exceeds the paint budget keep readable source. The phone opens
Mermaid as a fit-to-width diagram under that same budget. See the
[phone guide](../mobile/README.md).

When numbers are easier to see as a comparison, the manager can emit a `chart`
fence (bar, line, area, pie). The transcript paints the plot. A Table tab
shows the same rows. The phone paints that same fence. If the chart header
was redacted but the visible rows have one label and consistent numeric
columns, the app displays those rows as bars and marks the missing header.
The original chart type, title and unit remain unknown. Reopening a saved
answer uses the same display without changing the message. A truncated fence
waits, and a finished invalid body stays a code block. `zwai tui` still has
the JSON fence.

### When the model service fails

If the engine temporarily loses access to Gateway authorization information
during a turn, it checks again immediately. If that fails, it waits 5 seconds
before the next check and 10 more seconds before the last one. Network requests
can add to these waits. When the original model is authorized again, the same
turn continues with its completed tool results. **Stop** cancels the wait.
If access is revoked or the checks run out, the turn stops.

After a chat service fails, manager and sub-agents on that same service share
a 5 → 10 → 20 → 30-second capped recovery backoff, including new turns and
provider aliases. One probe tests recovery at a time. Stop cancels waiting and
the active request. Read-only answer classification uses its own recovery and
does not start this shared gate. A gateway 503 that explicitly reports no
healthy provider waits for route recovery inside the same model call, without
spending the turn's two model-error retries. Three consecutive refusals fail
the turn. Trace records `model_backoff` waits separately from actual calls.
PC and phone chat show one timed explanation per conversation and cooldown
generation. On desktop and Web, expand **Retry details** for the waiting steps
and Agent identities. After a turn ends, open its elapsed-time row to read
the earlier wait notices, including schedule-answer verification waits.

Model API errors retain their HTTP status and concrete rejection or decoding
cause. An empty 502 response does not imply invalid tool arguments.
Empty or HTML errors, and malformed successful streams, show a response-decoding
retry. Rate limits and 5xx keep their status category. Actual tool-argument
failures keep their own diagnosis. The public error omits raw bodies. Inspect
the original call through the same turn's Trace. An immediate completion stays
Idle when its send acknowledgement arrives later.

In the side panel, open **Trace** and click **Copy** next to the turn ID.
`zwai trace <id>` replays the turn's timeline, tool calls, and model calls
with billed tokens and recorded worker generations. Each turn uses a single
database snapshot. The CLI filters graph credentials even with `--full`.
The Trace tab shows the turn's status and cost.
Open **Full log** for the on-screen timeline.

## Goals, plans, and compact

Type `/` in the box, at the start or after what you already wrote. Paths
(`foo/bar`) and URLs do not open the palette. Picking **goal** or **plan**
writes the command. After existing text, the menu offers **goal** (as the
trailing marker) and **compact** only. Any other command token in the middle
of a message is ordinary text, on the PC, on the phone, and over HTTP.

A standalone `/goal` at the end of a message uses the preceding text as the
objective. This starts a new pursuit even when the previous objective is Done.
A bare `/goal` waits for an objective. Quotes, code, and paths containing the
literal suffix remain ordinary content. Leading `/goal` and `/plan` keep their
entire argument, including command tokens inside it. An IME objective glued
to the command, a fullwidth `／`, or the CJK punctuation comma `、` is still
the command. A raw `POST /turns` of that line is intercepted the same way.

**goal** sets a standing objective and starts pursuing it in this turn. The
conversation keeps pursuing it until the manager calls `complete_goal`, or you
clear it from the banner. A scheduled check cannot complete the objective
while its own manager-created conversation wait still has another fire. The
manager must first finish that wait with `report_schedule(keep:false)` or
cancel it. The final check can then complete the objective. Conflicting calls
return a recoverable tool error. Human-created waits and independent jobs keep
their own lifecycle.

For an ordinary goal the manager records what the whole request requires.
Expand **Goal checklist** in the conversation to see the conditions, checked
items, observations and next step. Exact counts and minimum targets are
tracked separately. For a minimum, a larger actual count also passes.
A continuing check created by the manager for this conversation can carry
the next step into its next instruction. Its timing and any manually assigned
title stay unchanged. Human-created checks and independent jobs are unaffected.

Completing one stage leaves the goal open. The manager must collect pending
workers or explicitly discard unneeded work, check each condition and submit
the final evidence before calling `complete_goal` separately. A first checklist
submitted as entirely complete requires a successful tool receipt from this
turn for each item. Edits start a new checklist. A manager cannot remove
conditions or lower an agreed total. Descriptive evidence is still the
manager's judgment. Use a command when you need an exact executable check.

Use `/goal --verify "<command>" <objective>` to give a goal an executable
completion check. Quote the command as a JSON string. The PC composer keeps
the typed punctuation in `/goal` drafts. The manager runs the check
with `exec` in the task's default working directory after finishing the
work and collecting delegated results. When the command exits successfully,
the manager can cite that call in `complete_goal`. The goal remains open when
the check fails or its execution receipt is missing or stale. The goal strip
shows whether the check is pending, failed with an exit code, passed while the
goal is still open, or needs to run again. After completion, expand
**Verification evidence** in the conversation history to see the original
command, output and result reference on Desktop, Web or a paired phone.
The registered check preserves any sleep in the command as written.

Reports that a future check was arranged are checked against saved, currently
effective plans before the manager's prose is shown. A failed or missing
scheduling call cannot support a success report. One same-turn correction is
allowed for a confirmed unsupported claim. Repeating it ends with an error.
Classification retries only that private candidate. A candidate is deferred
after three consecutive request failures, three consecutive invalid responses,
or six total attempts, and stays unpublished. Deferral does not consume the
unsupported-claim correction or replay tools. Desktop and phone retry details
show a safe reason, without the private candidate. Stop cancels verification.
Human guidance supersedes the old candidate.

Completion removes the goal strip above the composer immediately on PC and
phone. The stored objective, completion state, results, and history remain.
A mistaken `complete_goal` can be undone in that turn with `reopen_goal`, or
through the explicit `goal_resume` API or phone `resume_goal` RPC. Existing
completed records are not reopened by ordinary messages. A new explicit
`/goal` replaces the old objective, clears its completed state, and displays
the strip again. A live turn is steered so this round sees the new text.

A turn finishes after answer verification and worker ownership or collection
are settled. The runtime then continues, unless an active thread wake is
waiting on this conversation. Context pressure compacts in place. Hitting the
manager tool-round slice keeps the same turn going. In-flight sub-agents
survive a pursuing turn that ends while they are still running. If a
continuation only waits for delegated work, the engine can wait for a worker
to finish or for new input before calling the model again. Stop still works.
An empty continuation with no pending worker pauses automatic work.
If consecutive continuations repeat the same actions with unchanged results,
the manager is asked to change approach after the second one. A third match
pauses pursuit. New results or measurable checklist progress break the streak.
The banner explains the pause. Use **Start** to resume.
Hitting the auto-continue budget, or a stop, pauses the same way. The final
automatic continuation requires collecting or explicitly discarding pending
workers when no active conversation wake will take over. If it hits an
obstacle it cannot pass, it calls `block_goal` and stops. A crashed ordinary
turn that is not a recoverable model error does the same, and the banner shows
the public error.

An unverified scheduling claim gets one correction in that turn. Three
consecutive turns rejected for that reason pause pursuit with a separate limit
and retain each turn's error. Ordinary messages still leave that pause in
place. **Start** explicitly resumes it. Truncated tool JSON, a `429`, a
dropped stream, or a mid-stream TCP read timeout retries in-turn. The
transcript names the model service for a rate limit, an outage, or a dropped
connection. A failed model request does not count as an idle continuation.
If three consecutive ordinary goal turns exhaust recovery, the banner reports
the model failure and offers **Start**. A pending scheduled check keeps its
own timing. During recovery the manager must inspect previous effects before
repeating a write. The runtime rejects the same recent operation until a
separate inspection succeeds. This cannot identify every equivalent command
or prove what happened on an external service.
A TCP read timeout during a response has its own notice. For
the received bytes, last-read time and Gateway request ID when present, use
`zwai trace <turn>`. A concrete API rejection stays as that status and cause. Three
consecutive worker lifetime watchdog failures stop automatic resume: the turn
errors, its goal blocks, and its recurring check pauses. Inspect the worker
trace, model, and task before an explicit new message or **Start** retries.
Provider idle timeouts are separate. A context-window rejection is named and
compacted once. If the next call still does not fit, the turn stops. A
repeating scheduled check is paused so it cannot send the same prompt again.

When a Responses provider ends generation as incomplete, copy the turn ID
from **Trace** and run `zwai trace <turn>` (or `zwai.exe trace <turn>` on Windows).
The **model calls** section shows the reported reason and the Gateway request
ID when available. An explicit output limit links to **Settings → Swarm → Max
completion tokens**. You can also ask for a shorter answer or smaller tool
writes. If the provider omitted the reason, the error reports that directly.

**Start** resumes after a block, a cap, a hold, or a stop. An ordinary PC or
phone send while paused answers only that message. It preserves the pause and
the auto-turn count, and does not restart goal work. The paused strip and
**Start** remain after that answer. Active pursuit still resets its consecutive
auto-turn count when you send a message. If a goal has no observable
deliverable or stopping condition, the manager is instructed to use `ask_user`
once for that objective text before a new investigation slice. Answering that
question does not mark the goal complete. The goal strip stays available while
unfinished, including when parked on a scheduled wait. Start does not appear
while the objective is still pursuing between auto-continue sessions.

The goal text is editable in place, and a live turn is told immediately. The
runtime starts the next turn itself. A queued follow-up still wins.

**plan** unmounts write, edit, exec, and similar tools. The manager explores,
asks, and writes `$ZWAI_HOME/plans/<thread>/PLAN.md`. The banner displays the
formatted plan. Click **Planning** to fold or expand it. Choose **Edit plan**
to change the Markdown source, then leave the editor to save or press Escape
to cancel. Choose **Implement** to remount those tools and start the work. Entering plan
pauses an open `/goal`. Implement does not resume it.
**Implement** is hidden while you edit or save. If saving fails, the
editor keeps your text. Leave the editor again to retry the save or press
Escape to discard the edit. If another window changes the draft before
execution starts, the app stops and refreshes the plan. Review it before
selecting **Implement** again.
You can save changes while the assistant is drafting or waiting for your
answer. A proposal based on the previous draft cannot replace your edit.
Send a new planning request if you want the assistant to revise your version.
Implement uses the saved conversation draft. A copy of `PLAN.md` alone
cannot start work. To use a recovered file, save its text in the banner first.

Leaving planning keeps the draft. Only **Implement** sends it to the manager
as an approved instruction for that turn. When you ask a follow-up question,
the manager can see the earlier results. The automatic instruction to run
the plan stays in the original turn. Quoting it yourself is still part of
your message. With relevant project context enabled, implementation looks
up related records using the plan you approved. If the draft changes during
recovery, a newly recorded implementation stops for a fresh approval.
While answering or executing the plan, the manager cannot record progress
on a paused goal, mark it complete, block it or reopen it.

The optional screenshot tool saves an image to disk. It is unavailable to
the manager and workers while planning, even when enabled in Settings.
During planning the manager and workers can consult the project's notes and
skills. They cannot directly change them. Automatic review after the turn
has its own setting, described under [Memory and skills](#memory-and-skills).
The manager can check other active tasks and read its inbox. It cannot
send messages to other tasks or create, replace or cancel schedules.
The existing waits remain visible. If the engine cannot read the mode,
it stops before sending the manager request. A planning worker resumed
after restart can still inspect inputs, but cannot write files or run
commands. A worker whose panel permissions cannot be checked can only
inspect the panels. These restrictions also apply to new tool calls
from a worker whose earlier model request was sent before planning began.
Switching modes does not undo a tool call that has already started.

**compact** folds earlier turns into a briefing for later prompts. The
transcript you see does not change. A secondary **Context compressed** status
offers **View compressed briefing**. Expand it to read formatted Markdown.
The copy button below the briefing copies the original text. Old tool results that can be re-read are
cleared first. The briefing prefers a rolling session summary extracted from
the event log, so a long `/goal` does not teach the project's memory from a
compacted view. The same fold also runs on its own before a manager call would
exceed the model window after its configured maximum output is included. With
no known window it uses **Settings → Swarm → Auto-compact at (tokens)**
(default 80 000). Pin a cheaper summarizer under Settings → Models the same
way as the conversation namer.

For completed Gateway agents the preview also shows recent answers with
their **Trace** event numbers. An ellipsis beside a number means the answer
was too long or only partly available. Open the original conversation's
Trace to check the full result and its scope. If the evidence is missing,
the manager is instructed to flag the gap or repeat an authorized query.

Caps live in Settings → Swarm. See [swarm](CONFIG.md#swarm).

## Scheduled waits

The manager can arm a wake on this conversation (`schedule_wake`) or, on a
human turn, an independent job (`schedule_task`). `schedule_wake` does not
take an id. It arms or replaces the open wait. The host assigns the id.
Cancel copies an id from the open-wait list.

When the history needs several batches of policy classification, the manager
can continue in the current turn and arm the wait once those checks finish.
An explicit prohibition on parking this conversation still blocks the wait.

A successful check with another wake scheduled keeps its unfinished sub-agents
running for that next check. Pausing or cancelling the last wake stops workers
that have no continuing goal. A failed check also keeps workers that still
belong to an active conversation wake or an executable standing goal. Their
original IDs stay active in Agents. The check stays failed and unread. It does
not block the goal or immediately start another goal turn. The next scheduled
check, or your next message, can collect those workers. A consumed one-shot,
a paused, blocked, or completed goal, plan mode, or an exhausted goal budget
cannot keep an otherwise unowned worker running. Stop and resource or watchdog
termination still stop the workers.

If a recurring check still exceeds the model context window, its failed run
shows how to reduce the output budget or request, and that check pauses.
Replayed messages without billed usage, including Chinese and other non-ASCII
text, count toward compaction before the next model call. Resume a paused
check after changing the setting or the conversation.

If you explicitly prohibit parking this conversation, the engine preserves
that instruction and refuses both a new or replaced wake and a scheduled
report's `next_in_s`. The wait row stays unchanged. The human source is in
that turn's Trace. Assistant prose cannot create an armed-wait card. Only a
later explicit human allowance releases the prohibition. Reporting findings
without rescheduling, and cancelling a wait, still work. A source awaiting
policy classification also prevents arming until it can be checked. Manually
cancelling a conversation wait also withdraws that permission, including a
consumed one-shot or a wait the manager already cancelled. An ordinary
continuation keeps the restriction. Repeating the old cancellation preserves
any later explicit permission.

When progress is gated on time or a condition not worth polling now, the
manager is told to wake and end the turn when your conversation policy allows
it. A parallel `exec` that sleeps and then checks progress is fine. That sleep
and `schedule_wake` both bias the estimated remaining time short, so a check
lands before the work is already done. Extra checks are expected. A named
clock time you asked for is still honored.

**Scheduled** shows task names, plans, next runs, and enabled status. Use
**New task** in the header to enter the task and repeat plan. A new task
defaults to daily at 09:00. You can also choose weekdays, a day of the week or
month, an interval, or a one-time delay. Calendar schedules use the engine's
local time zone (exposed via tooltip and assistive description on the time
control). The table and conversation rail show
the next run in that same time zone when the engine reports an IANA name.

Click the task name to open its conversation and mark unread scheduled findings
or errors there as read. A new independent task has no
conversation until it runs. Its name is generated automatically on save.
**Run now** opens the admitted run's conversation as soon as the engine accepts
it. The **Enabled** switch pauses or resumes future checks. The **Next run**
column uses the engine's clock and shows **Running** during execution.
Completed tasks remain visible with their status.

Use **Edit task** in the row menu to change the prompt or plan. Existing
custom Cron expressions stay editable. Changing the plan recomputes the next
run from now. Saving only the prompt preserves the task name and next run.
If a save is refused, the dialog keeps your draft. Use **Runs in** in the live
task's editor to change its destination or choose the project for independent
results. The editor for a completed task shows its destination read-only.
A run in progress stays in the conversation where it began.

**Delete task** asks for confirmation, then removes the task from the table
and stops future checks. The conversation, historical results and files stay
available.
You can open a conversation from the sidebar while viewing Scheduled. Escape
cancels an inline rename or closes the focused menu or dialog. Press Escape
from the table to return to the previous destination.

An open conversation's right rail lists active or paused waits aimed at that
chat, and any job whose run created it. Completed or cancelled conversation
wakes leave the rail. With no current waits or creating job, the rail's
scheduled section is hidden. A one-shot leaves that section when claimed.
Its current execution can still be Working. Click a row to open that task's
editor.

An active wake on the open conversation shows a banner with the next check and
the wait's title or prompt, **Run now**, and **Cancel wait**. The same actions
sit on the armed-wait notice. Cancelling a thread wake also prevents the
manager from arming another wait in that conversation until you explicitly
allow waiting again. Sending “continue” resumes work and keeps that
restriction. Cancelling an active or paused wait while idle continues a
standing `/goal`. Run now fires the check ahead of its scheduled time. The
banner and armed-wait notice show **Last check** once the wait
has run. Both scheduled and manual checks update that time when the wait
returns. The next-check time follows the wait's cadence.

A scheduled check can return its result directly as text. Tools remain
optional. `report_schedule` can also report the result. Run now and checks
you watch keep their thinking and answer in the conversation, including
after reopening it. An unattended automatic check with no findings stays
quiet once it finishes successfully. A blank response with no tool result or
report continues once in the same turn. A second empty response visibly fails. This
also applies to **Run now**.

With answer verification enabled in **Settings → Swarm**, a check that
only announces its next action without a result can fail with
`scheduled_preamble_only`. The reply stays out of later conversation history.
Three consecutive failures of this kind pause that recurring check. Open
**Scheduled**, review the task description and the selected model, then
resume the check. An unchanged result or an explanation of a blocker can
still be a complete answer.

For long conversations, the automatic compression setting in **Settings →
Swarm** also limits how much history a scheduled check accumulates before
folding it into a briefing. This works for account models with large context
windows. To investigate a check, select its turn in **Trace**, expand the
full log and open the model call details. Older calls can lack finish data.

If the manager writes a tool call in its answer, the check tells you the
call did not run. It asks the manager once to use a structured tool call or
return a text result. A second printed call leaves the check failed and
unread. To inspect the original output, open **Trace**, expand the full log
and open the rejected output. Chat and the check summary omit its arguments.

If the manager keeps submitting the same finding, the check moves on to
verification. Trace keeps the calls and shows which original report the
repeat refers to. A series of different reports also moves to verification
after four successful submissions with no other work, once the current batch
finishes. Repeating the same interval during a check preserves the next
check time already confirmed in that turn.

An independent job keeps its results in its own conversation. Future checks
reuse the earliest unarchived conversation for this job in the selected
project that has findings, a failed check, or a check in progress. Each check
has its own turn, Trace, and inbox read state. A quiet check keeps its run
in history without adding unread findings. An unattended quiet check preserves
the conversation and its place in Recents when it has earlier findings or
errors. A quiet-only conversation from an unattended check is archived.
A manually run empty check remains accessible.

Desktop and Web conversation lists keep scheduled result rows on a single line
with a leading clock mark, without exposing raw schedule IDs; manage the task
from the **Scheduled** page. Paired phones continue to show **Scheduled
result**, the schedule ID, and any surviving source conversation. Earlier
result conversations keep their own history. The result conversation’s
**Scheduled check.** notice stays visible when the execution process is folded.
Workers cannot schedule.

A conversation whose next turn is a parked wait keeps a clock in the list, so
it does not look Idle. The title bar says **Waiting**. That banner is not a
row in **Pinned**. A collapsed folder that still has a live turn or a wait
keeps the mark on the directory.

A task that finishes while you are elsewhere keeps a static completion mark,
different from the running pulse. Collapsed projects show it at the right of
their title. The paired phone keeps unread completions above its folders. Open
a task to read its rendered result and clear the mark. Automatic reconnect and
background polls leave it unread. A failed read acknowledgement keeps the mark
and shows the error. Quiet checks and user cancellation do not create a
completion mark. The phone hides an earlier unread completion while that
conversation is running, waiting, or asking for an answer. The result stays
unread and can reappear when the conversation becomes idle. That does not send
a read acknowledgement. Status is matched by conversation ID, so separate
tasks with the same title remain separate. Older PCs that omit completion
watermarks keep ordinary phone conversations and scheduled checks usable. The
phone does not send the optional read acknowledgement to those hosts. See
[F-125](FEATURES.md#f-125-unread-completion-attention).

## Files and the workspace

New conversations have a directory of their own. In a project it is
`<project workdir>/.zwai-tasks/<thread-id>/`; standalone tasks use
`~/.zwai-swarm/workspaces/<thread-id>/`. **Files** starts in **Task files** with
**Results** (`results/`) expanded. **Working files** (`work/`) and **Uploads**
(`uploads/`) start collapsed. **Project folder** browses the current project's
shared files and task directories without upload or delete controls. Results
are files the agents explicitly save there; a text answer does not create one.
The default destination for a new deliverable is **Results**. When you
specify a destination, the manager is instructed to use that location and
avoid an extra copy. A file named with a relative path is resolved in the
working directory. Attached uploads have their own recorded location.
The chat normally uses Markdown. For a direct machine-readable response
the manager is instructed to omit formatting and extra commentary.
Existing project conversations use their original shared folder and links.
Renaming or moving a new task, or editing its project's workdir, does not move
its files. Deletion only cleans up app-managed task files; external workdirs
and their tasks stay on disk. Filter the **Files** tree at the top or expand
a directory. On Web and Windows desktop, hover over a file or open its
preview and choose **Download** to save a copy. Desktop users can also use
**Show in file manager** to locate the original. The desktop toolbar
opens the workspace in the file manager. The selected directory keeps a button
to open that folder. Click a file or press Enter to preview it in the right-hand
**Files** workbench without blocking the conversation or composer. Below
1120 px, opening a file uses an independent full-screen preview modal (and
shrinking below 1120 px while actively reading an inline preview keeps that
file visible in a modal without popping up hidden background tabs). Single-click
reuses an italic preview tab immediately; double-clicking a file, clicking the
pin icon, or double-clicking a tab pins it so multiple files stay open side by
side in the tab strip. Left and Right move focus and selection between file
tabs. Inside the workbench, `⌘W`／`Ctrl+W` closes the current file. If closing
or pinning removes the focused control, focus moves to the selected tab or back
to the tree after the last file closes. The tab strip also supports wheel
scrolling and middle-click close. Use the **Files** toggle on the tab strip to
show or hide the split directory tree beside the preview whenever the panel is
at least 520 px wide (narrower panels hide the split tree automatically so the
preview stays readable). **Cite `@path`** inserts a path into the composer.
Task files use workspace-relative paths. A project file uses the project
directory selected when that file was opened. **Open full-screen preview**
expands into the modal (pressing `Esc` returns focus into the workbench with
open tabs intact). The right panel auto-widens for reading, remembers its
dragged width, and leaves at least 360 px for the conversation when docked. It
restores its compact width once all file tabs are closed.
In a completed answer, click a relative file path written with either
`\` or `/` to open the same preview. If **Results** is empty, the link
can still find a file under **Working files**. When several paths match
and none matches exactly, choose the intended file. External web links keep
their original destinations, even when the URL contains a file preview
fragment. Windows named streams stay plain text. HTML opens in
a sandbox without access to the app origin and can switch back to source. CSV
and TSV open as tables. DOCX, XLSX, PPTX, and EPUB show their saved package
content. SVG stays source. Images offer zoom, actual size, and fit to window.
Enlarged images scroll in both directions. Refreshing or reopening restores
the default fit. The tree starts at the workspace root. Opening a folder loads
that folder's complete contents. Each search checks whether the workspace
directories have changed and waits for a fresh scan if needed. Files added
or removed outside the app are reflected when you search again. Refresh,
upload and delete also start a new scan.

Open a saved DuckDB database (`.duckdb`, `.ddb` or `.db`) and use the table
selector to switch between schemas and tables. Column types appear under
the names, including for empty tables. Use the arrows below the grid to
move through 50 rows at a time. The preview lists up to 1,000 stored tables,
shows their first 64 columns and marks values longer than 512 characters
with an ellipsis. Click a long value to expand its preview. The picker omits
views. The footer shows the visible row range and total row count.

Select **SQL** to edit the generated query, enter a single read-only SELECT
(including WITH), or replace it with a WHERE clause for the selected table.
Choose **Run query** or press Cmd/Ctrl+Enter. The footer reports the number
of result rows after your filters, grouping and limits, along with the selected
table's total. Paging uses the last query you ran. **Reset** or switching
tables clears the query. Each page runs the aggregate and row query separately.
Use a stable ORDER BY for paging and avoid random predicates when comparing
counts with rows. Writes, multiple statements and external file reads are
unavailable.

Turn on **NULL rates** to see the NULL count and percentage under each
displayed column. The denominator is the whole table or the complete query
result, including rows on other pages. Empty strings and whitespace count as
non-NULL values. A dash means there are no rows. Computing rates may scan
large columns. Leave the option off for faster browsing, or select fewer
columns in SQL.

Desktop and Web read byte ranges on demand, so the usual 8 MiB preview
limit does not apply. Use a complete, unencrypted database with changes
checkpointed into the file. The preview does not load a separate write-ahead
log. The reader closes after each page. Switching tables, paging or choosing
**Retry** opens the saved file again. The preview finds the same schema and
table by name. If the table has gone, ordinary browsing opens the first
available table. Active SQL requires a reset or another selection.
If the page has gone, it returns to the first page. Use **Refresh** to see
changes while staying in the preview. The displayed rows do not update in
the background. If the file keeps changing during a read, let the writer
finish saving before retrying.

Open a supported audio or video file and select **Play** to stream it. Use
the playback controls to pause or seek. M4A opens in the audio player.
In Web mode, **Download** saves the original file. In the native desktop app,
**Show in file manager** opens the location of the local file.

On macOS and Linux the title-bar terminal (⌘J, and every click on the icon)
starts a real shell
in the task's `work/` directory, matching the agents. The project terminal
still opens the project root. Changing the Files view does not change either
working directory. The integrated terminal follows the app's light, dark, and color
theme, including a hidden tab. Appearance **System** follows the system while
it is running. Explicit Light or Dark stays fixed. On Windows, agents can run
PowerShell commands through `exec`. The interactive terminal is unavailable.

## Projects

Work that comes back belongs in a project. The title bar shows the conversation
name followed by the project name, when present. A draft outside a project
leaves the title area clear. The project list
follows last use. Drag a row to pin it. The sidebar's **New conversation**
opens the home draft in **Conversations**. Hover a project and use the
new-conversation control on its row for a project draft. Click a folder to collapse its
topics. On **Projects**, click **Pinned** or **Projects** to fold that
section. Pin a topic from the row menu to keep it in **Pinned**.

On **Conversations**, hover a row or move keyboard focus to **More**, then
choose **Pin**. It appears in **Pinned** above the list, newest pin first, and
keeps its place in the regular list. Click **Pinned** to fold or unfold it.
Pinning a conversation opens that section, and the browser remembers its
fold state separately from **Projects**. Pins persist across reloads.
Choose **Unpin** from either copy to remove it from **Pinned**.

The sidebar lists each project's conversations under its name. A folder, and
Conversations, shows the five conversations active in the last seven days.
**Show more** reveals the rest. A conversation that is mid-turn keeps a
progress mark in that column even if you are looking at another one.
Projects created or renamed on a paired phone appear automatically in the
desktop or web sidebar on its next refresh, including empty projects.

**New project** asks for three things:

- **an instruction**, added to the system prompt of every conversation in the
  project. It is the business context. Settings → Personality is how you like
  to be worked with. When the two conflict, this project wins;
- **a working directory**, an absolute path that already exists and must be
  writable to create new tasks. Agents can explicitly use it for shared
  project work with your existing permissions. Leave it empty and zwai
  keeps one for you. It does not modify your repository's ignore rules;
- **memory**, on by default.

An agent can propose a complete replacement. Open **Review proposed
instructions** in the sidebar or choose **Edit** on the project. Compare the
current instruction with the proposed text. **Approve replacement** applies
it to subsequent turns across the project. **Reject** keeps the current text.
Closing the editor leaves the proposal pending. A manual instruction change
also dismisses a pending proposal. Memory and Skills are separate.

Under **Version history**, choose a version, review the full text and select
**Confirm restore**. Each replacement archives the previous instruction, so
you can undo a rollback. History starts with the text present at upgrade.
Keep project backups private because they include previous instructions.

In the desktop window, **Choose directory** opens the system folder picker.
Cancelling keeps the current value. A selection error appears below the field.
The browser keeps manual path entry and the empty managed-directory option.
Saving checks that the selected directory still exists. A non-empty working
directory keeps its path whitespace, including a folder name ending in a
space. Empty or all-whitespace still uses the managed directory. See
[C-026](CONTRACTS.md#c-026-project-working-directory-selection).

Use the project's menu → **Summarize project history** to open an explicitly
titled conversation in that project and request a source-backed report. This
keeps your existing composer draft in its original conversation. You can also
ask an existing conversation about earlier discussions. The manager and its
workers choose their own read-only SQL through `query_history`. Memory can be
off. Only the menu entry produces the host-rendered source-backed report.
An ordinary history request gets an ordinary answer, including when a
worker checks a source or the project graph is off. The SQL appears in
that tool's row and the Trace tab.

In a project conversation, the SQL views expose only that project's retained
records. Query predicates cannot switch projects. After moving a conversation,
a history tool created before the move can report a scope change. A new
turn uses the new project. A standalone conversation
retains access to history across projects. Agents keep their existing full
filesystem and exec access. The report displays complete cited original
records, followed by labelled suggestions and open questions. Historical
statements do not establish approval, current implementation, or independent
verification. Only the cited range is reported. Reading history does not
itself save a summary or change Memory. See
[C-036](CONTRACTS.md#c-036-original-history-is-queryable-through-read-only-sql)
and [table semantics](DATA_MODEL.md#read-only-history-sql).

## Work records

While agents work, they can keep a graph of what the work is about and an
ordered to-do list. Open **Work records** in the right inspector to read it. The
graph is on top and the to-dos are below. The legend in the graph's upper-right
corner lists the kinds currently drawn, with a color swatch for each. A node is
one thing of a catalog kind. A real subject is still drawn when it has no
supported relationship. When the right inspector is too narrow to show every
tab, choose a hidden tab from **More**. The selected tab stays visible, and
hidden tabs return to the tab strip when the inspector is widened. **Full screen**
opens the graph large enough to read.
Arrows show direction. Open a node to see its recorded relationships. Each to-do shows its state in text, and completion needs
evidence of that specific action. New GitHub repository roots appear as code
repositories. GitHub issue and file pages appear as URLs.

Agents write findings with `update_graph`. New completed turns also add their
supported tool receipts automatically. **Replay into the graph** adds
supported file and Web tool results from completed rounds using their saved
receipts. A file node displays its name and keeps the full path in its details.
Process documents created by agents in the task work directory remain in the
tool history. Existing materials and deliverables can still appear in the
graph. Previously recorded process files disappear from task and project views
as soon as the original receipts identify them, without clearing the graph.
Replay runs locally without a model. Results whose task
link is already stored are skipped; running it again fills that link in on an
older graph. If the graph has records, choose whether to keep them or
clear the task graph first. Clearing also removes records that local replay
cannot reconstruct.

Use **Subjects and relationships** to find named subjects and explicit relationships in
the task's saved messages. Subjects appear first. If relationship extraction
fails, the saved subjects stay visible. A pattern can be too vague to
identify a subject. A relationship needs a quote naming both subjects.
Open **Trace** to see which proposals lacked this evidence. Running the
action again skips excerpts that have completed both stages.
**Enrich from text** also handles
changes to existing relationships and to-dos. The two enrichment actions use
the conversation's selected model and cite the original messages. Replay and
enrichment require an idle, writable conversation.

To add a missing relationship, select text in one saved conversation message
and choose **Update work records**. The draft carries the original words.
Choose or add the two subjects, enter the relationship and save. To change an
existing relationship, open it in a node's details and edit, replace or
withdraw it. **Undo** in Work records reverses the latest correction as long
as the affected relationship has not changed since. Corrections apply to the
task view. The project view changes when you explicitly merge the task.

When inspecting a `read_graph` call in a desktop or Web conversation, the
collapsed tool row shows the supplied fields and values. Open it to see the
returned records or error.

**Work records** opens **Current task** by default. For a task in a project,
use the dropdown to switch between **Current task** and **Project graph**.
Use **Merge into project** from the task view to copy its recorded findings
and to-dos to the project, where matching subjects and links merge. The panel
stays on **Current task**. Select **Project graph** in the dropdown to see the
shared findings. [Work graph](GRAPH.md) describes merge behavior and evidence.

Each dot in the graph is a **subject**: an address, a domain, a company, a
repository, an account, a table, a file, a query, whatever the task is about.
The node's color identifies its kind, and its name comes from its attributes.
The relationship label describes the connection between two subjects. A
subject is a **lead** until the agents show it is right,
then **confirmed** with evidence, or **retracted** when they show it is wrong.
A retracted subject stays, greyed, so a dead end is not repeated.

The ring around a dot says how far its analysis has gone. The state is derived
from the to-dos about it, not set by anyone:

| ring | meaning |
|---|---|
| dashed | not analysed yet, or waiting for a to-do that is open |
| flowing dashed | a to-do about it is in progress while the turn runs |
| solid | every to-do about it is settled |
| greyed | retracted |

A new to-do about a settled subject reopens its ring. With reduced motion on,
the flowing ring is a static dashed one.

Each to-do shows its status. A done to-do is struck through; a failed one shows
the reason. The order is the priority. **Click a to-do** to highlight the
subject it is about and everything its settlement brought in; click it again to
clear the highlight. **Click a subject** to open its details (kind, status,
ring, evidence count and attributes) and to filter the list to the to-dos about
it and the one that found it; a chip above the list, or the details' close
button, clears the filter. A
credential an agent stored shows as a mask, never its value. A very large graph
shows a bounded selection and says how many subjects are shown. If the live
connection drops, the panel says updates are paused and reconnects.

Each dot also wears its kind's white icon, so the legend and the canvas name a
kind the same way. The legend in the top-right corner is a row of round kind
buttons, as in the EASM graph: each shows only its kind's icon, and the name and
how many subjects of that kind the graph holds sit in the accessible name and
the menu it opens. Use Enter or Space to open a focused kind button, the arrow
keys to move between actions, and Escape to close the menu and return focus to
the button. If the legend wraps, the drawing starts below it. The menu hides a
kind (re-attaching visible children to their nearest visible ancestor and
remembering a prior merge when shown again) or merges it into a
group node hung directly off the root, starting folded with `+N`; clicking `+N`
expands that kind's members while other groups stay folded, clicking a group
node lists its real members in the details panel, and a second menu choice
splits it again. A kind that holds only the anchor root stays fixed so it is
never hidden or falsely marked merged. A hidden entry dims but stays, and
**Show all kinds** reserves its toolbar slot and appears whenever a kind is
hidden or only some kinds are merged. The toolbar's layers button toggles
merging every shown kind (including kinds that arrive later) into star-shaped
collapsed groups around the root. Hovering an expanded
member reads its real ties from the unmerged graph, temporarily revealing any
related nodes hidden inside collapsed groups or branches and drawing the real
relationship arrows until the pointer leaves. Between any two nodes the canvas
draws at most one straight line (preferring verified links over scope or
unverified ones), while all recorded relationships remain in the subject
details. A to-do or corrected relationship that is highlighted lands on a
folded group until it is expanded. The most
connected subject stays drawn when its kind is switched off and carries two
concentric rings with a soft glow, matching the EASM graph. Hidden subjects keep
their places in the layout, and switching between task and project graphs starts
with a clean fold state.

The sidebar shows names when up to 8 node centers are in view. The full-screen
graph does the same for up to 30. Above those limits, only hovered and selected
nodes show names. Labels need enough space to avoid other names, nodes and
fold badges. You can also point at a partially visible ring or badge to see
its name. Sidebar labels use one line. Hover for the full display name.
Full-screen labels wrap to two lines.

A subject with subjects below it carries a
small badge on its lower-right diagonal: folded, the badge stays visible and
counts what it hides (`+3`, capped at `99+`); open, it reveals `−` when you
point at the subject. Click the badge to fold or open that
branch. Folding follows verified relationships only, so an unverified legacy
replay link is drawn without deciding which branch a subject belongs to, and a
repeated relation between the same two subjects counts once. A folded branch
keeps its place too, so opening it puts the subjects back where they were. The
count covers the branch itself: on a page that shows only part of a large graph
it covers just the subjects shown here, and the panel says so, and a subject
whose kind you switched off still counts because folding is what the badge
describes.

Pointing at a subject highlights
the path from it back to the root together with everything below it, fades the
rest, and draws any cross-branch verified relations from that subject as overlay
arrows while lighting their far ends. Hovering wins over a to-do highlight, and
moving the pointer away brings the to-do highlight back.

**Settings → Swarm → Conversations → Work records** turns it on or off. A turn
keeps the setting it started with; switching it off stops writes at once and
hides the panel. See [swarm](CONFIG.md#swarm). Planning mode can read the graph
but not write it. On a paired phone, **Work records** shows the same graph and
to-dos; see [mobile/README](../mobile/README.md).

## Distill a project

Open **Distill** from **Memory**. Choose **Latest turn** for
the most recent successful turn, **Current task** for this conversation or
**Current project** for the project's retained conversations, including archived
ones. A single background review can save notes and Skills.
The panel shows the result and a link to an original Trace. Failed
turns can contribute explicit human requirements to notes.

For **Current task** and **Current project**, the progress bar shows how many
historical records it has processed and how many remain. You can pause and
continue from the last saved batch, including after restarting the app.
The panel shows the saved scope. When a batch stops with records remaining,
the toolbar offers **Resume distillation** for that same scope.
The review covers the completed history at the time you started it. By
default, long records are reviewed as excerpts or skipped when they exceed
the read limit. The panel shows those counts separately. Choose
**Current task · Full text** or **Current project · Full text** to read
eligible long records in segments. This can require more model requests.
The panel tracks the current record's segment progress and counts the
record as processed when its last segment commits. Resuming keeps the saved
reading mode and segment position. A failed or unfinished tool result
is skipped as a whole, even if the failure appears outside the segment
being read. This check also applies when you resume. A malformed tool
response that looks like a JSON object and exceeds 64 KiB may be skipped
when its status cannot be checked. Successful observations from the same
conversation remain eligible.
If a citation remains invalid or a temporary model failure ends a batch
before a write is attempted, the reviewer retries that batch once. For a
failure that needs a settings change, follow the message in the panel,
then choose **Resume distillation** to keep the progress already saved.

With project memory and **Review a conversation when it finishes** enabled,
the automatic review of a successful turn considers notes and Skills together.
It only saves findings worth keeping, and the turn receipt lists the writes
that landed. For incremental extraction across
multiple conversations, create a recurring task for the project in
**Scheduled**. Set a time window that matches the recurrence, specify which
history to read, and ask the agent to check existing pages and cite original
records before recording changes. To work through the pending queue, give a
project task a bounded set of lint items to review, including instructions on
when to leave a source or page unresolved. Turn results and Trace show the
actual reads and writes. Each schedule uses the ordinary project tools.

## Memory and skills

Use **Settings → Memory → Enable memory** to turn memory on or off.
With the defaults, agents can save useful notes and skills after a conversation
and use relevant project knowledge in later conversations. Turning memory off
keeps your saved content and preferences. Installed skills remain available.
Re-enabling memory respects each project's own switch.

For individual controls, expand **Advanced settings** while memory is on.
You can also search Settings for a specific option, such as **Per-note cap**.
Opening or closing this section does not change the saved choices.

Use a project's **Memory → Long-term knowledge** on desktop or Web to keep
details that only matter on some tasks. Keep a rule, its conditions and its
exceptions together. Separate independent facts with a blank line. Save the
document to keep it outside the notes budget. If another editor saves first,
copy your draft before reloading. Automatic review leaves this file alone.

**Settings → Memory → Advanced settings → Relevant project context (experimental)** is on by
default. For projects with memory enabled, it sends selected paragraphs and
matching project findings to the conversation model, including workers.
Turn it off to stop these selections and topic lookups. If an older version
saved your settings without the switch, check it again after upgrading.
Matching uses words and adjacent pairs of Chinese characters. An oversized paragraph is skipped whole. The last
few skill summaries may change with the request. Keep essential instructions
in the always-included notes. To make a task finding eligible, confirm it
with evidence and use **Merge into project**. Graph tools must also be on.

If no matching paragraph or graph record fits, zwai also checks Chinese
and English aliases for project relationships. The agent sees each matching
relationship in its original wording with its own source reference. This
local lookup uses the same space and makes no extra model request.

When space runs out, the first fitting match keeps its space. Among
the remaining records with equal scores, shorter records go first.
If your request names a single Markdown heading and that heading is
already among the results, unused space can hold other whole paragraphs
directly under it. They can contain conditions that use different words.
This stops at the next heading. A section can still be incomplete.

The agent sees whether all knowledge paragraphs were included or some
may be missing. Complete matches and unambiguous excerpts that include a
heading are presented in document order. An excerpt may skip other headings.
When there is room, the agent gets a reminder to check which rules apply
and to decide each requested property separately. It may see a short,
complete reference again with punctuation breaks. This leaves your original
text and its punctuation intact.

The agent can also call `read_project_topic` to list headings or read a section
including its subheadings. It can search current notes and skill descriptions
by phrase. A file without headings can still be searched by phrase. A tool
page identifies when it contains the entire knowledge file. An exact,
complete earlier note can locate its current replacement
within the retained history. Only the current wording is returned. Each
page adds tool output to the conversation. Changes between pages require
a fresh lookup. This view updates when you edit the sources. It never
rewrites Long-term knowledge.
The tool guidance asks the agent to check the trigger, prerequisites and
exceptions for each decision. It cannot enforce that a model applies the
retrieved evidence correctly.

When **Relevant project context** is on, the agent can see a second view
of numbers in a small CSV it reads. It compares whole numbers in a column
with standalone numbers from your project notes that fall in the same
range. Each record keeps its own comparisons, including when several
records share the same first field. The first row provides possible column
names. The comparison skips numbers with a sign, a decimal point or
leading zeros. The agent still has to check whether the units and rules
match. When there is no applicable number to compare, a table of three
or more columns may instead show each value beside its column name.
This helps distinguish adjacent fields with similar values. The first
row still needs to be checked as a possible header. The original file
and its recorded read result stay unchanged.

When an agent looks up a project topic and tries to write or edit a file
in the same response, the lookup runs first and the file stays unchanged.
The same rule covers submitting a plan and updating notes or skills.
The agent can submit the change separately after reading the result.
The app never retries a refused change on its own.

Automatic review and manual distillation can add an independent requirement,
append a supplement or exception to a note, or replace a corrected rule.
An append keeps the original wording. If all cited events are older than
the newest evidence for the current edit, the review refuses the edit,
including a deletion. A delayed supplement can also be refused. Check the
sources before editing a note yourself. The reviewer still decides whether
an assertion is a correction or a supplement.

A tool can return a refusal even when the call reaches the service.
Failed and unfinished requests stay in Trace. The reviewer sees them
marked for diagnosis only. They cannot support a memory change or mark
a task complete. A later successful check can support a correction.

Expand a review change to see the source event numbers for notes and skills.
Where available, the same task's graph records that cite those events appear
alongside them. Open Trace for the source turn to inspect the original events.

Turning off memory blocks new skill and topic lookups in an active task,
including workers and planning. Switching off **Relevant project context**
alone leaves recorded skills available. If you move the conversation, a
pending read stays with the original catalog while both projects allow
memory. A later turn uses the new project.

If you move a conversation while the assistant is responding, its pending
note and skill edits cannot follow it to the new project or change the old
one while the conversation is elsewhere. Turning off project or global
memory also blocks these edits while the switch is off. This does not
recall information already sent to the model.

If you turn off automatic review while a review is waiting, it won't send
a new model request. If an automatic request is already running, its reply
cannot save a new note or skill while that switch is off. You can still use
**Review now**. Turning off the project's memory or all memory also blocks
pending manual changes and automatic skill consolidation. Moving a conversation
does not redirect an old review. Changes already saved stay in place.

With memory and auto-review on, each successful turn is reviewed even if the
manager already wrote memory. A failed project turn may retain explicit human
requirements as notes, without learning skills from failed work. Cancellation
does not start an automatic review. Notes are short facts whose absence would
misdirect future work. Skills are reusable procedures. Constraints needed only
inside one workflow belong in that skill.

Agent-written notes should make sense without the original conversation. They
name the subject in complete sentences and preserve the conditions, exceptions,
versions, numbers, units and success criteria that determine when the note
applies. Shortening a note should remove repetition while keeping its meaning.

The next conversation in that project starts with the notes in its prompt and
an index of the skills, and opens a skill when it needs one. Sub-agents on
that conversation get the same snapshot and can open a skill. They cannot
write the store. Their report back to the manager is the task result, plus at
most a short durable note if something would change later work.

A conversation that belongs to no project does not grow those notes. A finished
turn can still record a procedure in the shared skill library
(`library/skills/` under the data directory). The next conversation outside a
project starts with that index. Open **Memory** on that conversation to read
the files, then **Copy** one into a project. **Update** on the copy pulls a
later change from the library.

Skills are behind **View skills** on the project menu, which opens the
**Memory** tab. Expand a note to read its complete text. Choose **Edit notes**
to edit the Markdown or **Note activity** to see usage and dates.
**Save notes** appears after the draft differs from what is stored. New notes
need at least one letter or
number in any script. A refused save leaves your draft open for correction.
You can keep, correct, or remove older entries that contain only punctuation
or symbols, and you can clear the notes by saving an empty editor.
**Note activity** shows each project's notes with creation and update dates,
model activations, explicit views and the latest time for each. Choose a sort
order to find recent or frequently used notes. A manager execution counts one
activation for each note it successfully loads into its model prompt. Open a
note in **Note activity** to record a view. Sorting applies to the activity
list. The Notes editor follows the saved document order. Older dates may be
unknown.

**Improve notes** sends the current notes to the project's review model for
wording suggestions. The dialog shows whether it is reading the notes,
waiting for the model, receiving its reply, or checking the suggestions.
After 60 seconds it stops the preview and offers **Retry**. **Cancel** ends
the current preview. When the suggestions are ready, the dialog shows the
complete original and replacement text and explains what each edit clarifies.
Each replacement should say when the note applies and what to do or conclude.
Formatting-only changes and suggestions without an explanation keep the
original text. Select changes after checking their meaning, including
scope, exceptions and negation, then choose **Apply changes**. A preview can
only suggest replacements for existing entries in their original order.
Suggestions that change checked literals or cannot be stored as a single note
leave that original entry intact. Other suggestions remain available. The
editor checks the total character budget for the selected changes and refuses
a save if the original revision has changed. Approved wording changes retain
the existing note IDs and usage records. Use **Edit notes** for factual corrections.

Under **Settings → Memory → Advanced settings**, enable automatic archiving to clean up generated
notes periodically. The default policy archives generated notes inactive for
at least 90 days with zero recorded uses. You can change both thresholds.
Creation, edits, model activations and explicit views all count toward recency.
The archive keeps the full note text in `notes-archive/` inside the project's
memory directory. To recover a note, copy its text back into the Notes editor
and save.

Skills can be read, copied, and deleted.
**Copy** writes a separate copy into another project. Editing either side
leaves the other alone. The copy remembers where it came from. **Update**
pulls a later change from that project when this copy was not edited. If both
sides changed, it asks before replacing the local steps. Nothing is written
back. An unmodified copy still tracks the original project. An edited copy is
what the next project receives.

**Review now** re-reads the last successfully completed turn. Note changes
stay in a draft until the complete proposal passes validation and its original
revision still matches. A refusal or conflict leaves the stored notes intact.
Skill changes remain immediate and may survive a later note refusal. This is
not one transaction across notes and skills. If review fails, the transcript
and Memory panel show its stopping reason, proposal count, and refusal
categories. They distinguish notes that did not commit from skill changes
already saved. The failure's **Trace** button opens the original turn's Full
log. These checks verify source identity, exact quotes, and numeric spelling.
They do not prove semantic truth. Set **Settings → Memory → Advanced settings → Review thinking**
to choose a separate reasoning level. The default uses **Low**. Choose
**Inherit conversation** to preserve the reviewed turn's choice. Only the
default is optional: if the endpoint rejects it with HTTP 400, review retries
once without `reasoning_effort`. An explicitly chosen or inherited level keeps
the endpoint's error. See
[C-025](CONTRACTS.md#c-025-memory-review-evidence-and-commit).

The panel says when it is reading and what it decided, including when it kept
nothing. A write that landed is also named in the transcript (`Memory updated:
…`). **View details** expands the saved additions and deletions. If you were
mid-edit when a review wrote, the panel lets you keep yours or take the new
ones. Correcting a wrong note matters: it would otherwise be repeated in every
future conversation.

Notes are budgeted (`memory.char_limit`, default 2200 characters; one agent
note is also capped at `memory.entry_max`, default 360). Once full, a write
that would grow the notes is refused. Review can shorten or replace
source-supported related notes before adding a new one. It must not clear
unrelated notes to make room. Creating a skill that already covers the same
subject is refused. The result names the existing skill so the next call is a
patch. Skills that share a name stem are refused the same way, and leftover
families are folded into one skill after a successful turn, including when
auto-review is off. Failed-turn requirements-only reviews do not fold skills.
Editing a skill file by hand does not fold until the next turn. **Tidy memory**
on the Memory heading still folds leftover name-stem families, then asks the
model to curate the whole catalog. That is a real reviewer call. Reload first
if you edited files outside the app.

Requested project **Tidy memory** also merges duplicate skills, reviews stale
candidates, and corrects notes/skills classification. Moves preserve source
text. The target is saved before deleting the source, so failure may leave
duplicates. Retry reuses an identical target and never overwrites different
content. Post-turn review and workers cannot move memory.

The Memory panel shows agent view counts, the last view time, what each skill
costs, and how much of the index comes from skills no agent has opened.
**Settings → Memory → Advanced settings** controls the stale-candidate threshold
(`memory.skill_stale_days`, default 90 days). Stale skills are candidates for
review, never automatically deleted. Usage does not rewrite skill content.

Session briefings and successful-turn reviews also receive worker lifecycle
facts from the stored event log. A historical worker being restored is
different from a new worker, and a refused creation call creates none. Earlier
briefings and assistant claims are labelled as model-written claims. This does
not delete existing notes or skills. Correct a wrong saved note in Memory and
inspect the relevant turn in Trace.

Memory lives in the data directory, never in your working directory. A
procedure that already lives in the repository is a file there, not one of
these skills. Deleting a project deletes its conversations and its memory.
Files in a working directory you chose are left alone. Budgets are in
[memory](CONFIG.md#memory).

### External skills

From the project menu, open **External skills** and choose **Install external
skill**. Select a ZIP with one [Agent Skills](https://agentskills.io/specification)
package. Put `SKILL.md` and its resources at the ZIP root or in one enclosing
directory. Packages from Codex, Hermes, or Claude can use the same layout.
zwai reads the standard `name` and `description` fields and preserves the full
package.

After installation, a new turn in that project can select an external skill by
its summary or by the name you give it. `load_skill` opens the instructions
and supplies the package directory. Install packages from sources you trust.
Any later script execution uses the agent's existing tools and access.
External skills work with project memory disabled and may share a name with a
learned skill. To replace one, remove that external package before installing
its replacement. A downloaded package stays in the selected project.

## Keyboard

Click the search icon beside the sidebar logo or press `⌘K` to search conversations.
Use Settings → General for theme, language, conversation width and transcript mode.

Enter sends (or queues a follow-up while a turn is running) · ⌘Enter steers
the draft into the current turn · Shift+Enter a newline · `/` at the start of
the box opens built-in commands · `⌘K` command palette (titles, bodies, and
meaning when embeddings are on) · `⌘N` new conversation · `⌘F` find in the
open conversation · `⌘B` hide or show the list beside the icon rail · `⌘\`
toggle the right panel · `⌘J` open a terminal in the current project or
conversation directory · `⌘,` settings · `Esc` closes the active preview, find
bar, or other local overlay, and never stops a turn.

## Continue a task from another computer

Open an ordinary conversation on the computer that should do the work. From a
paired phone, select that computer and open its conversation. In your message,
name the source computer, its project and the task to continue. Both computers
need to be online and authorized under the same account on a Gateway that
supports desktop communication.

The acting computer reads the matching task's visible history, brings over the
files it needs and saves its work in the current conversation. It can look up
archived tasks. If the names match several sources, specify which one in the
conversation. If a transfer expires, the source restarts or a file fails
verification, ask the acting computer to fetch that file again. The new
transfer reads the current source file.

During planning the assistant can inspect history and list remote files.
Importing those files requires an execution turn.

## Account and a paired phone

The phone defaults to **Account** mode. It opens User center and requires an
approved sign-in before showing conversations or connecting to a PC. Signing
out or losing authorization returns to that gate. The toolbar and User center
show the user's public avatar, with an initial when the image is unavailable.
Account mode hides personal Models, Add a PC and Unlink; it connects only to
computers belonging to the current account/device. Without a ready PC engine,
it shows connection guidance and retains the open conversation and draft for
reconnection. The PC's model policy controls composer selection: ordinary
gateway accounts may choose models; managed third-party accounts use the preset
and show no model controls.
Saved personal providers, anonymous bindings and their history remain stored.

Click the User center portrait three times, with no gap longer than 1.2 seconds,
to switch between **Account** and **Local**. The choice persists on this phone
and does not change the PC's mode. Local exposes the existing personal-model
and anonymous pairing controls. While signed in, it also displays the separately
authorized third-party preset and Gateway model catalogs in their own groups.
Denied or empty sources are hidden; matching model names keep separate routes. A generic portrait on the login screen also
supports this explicit switch. Switching closes the old phone page/connection.


The circular **Account** button at the bottom of the left rail opens the
account menu, even when the conversation list is hidden. In FOFA desktop
mode, **Sign in** starts the same browser request as the welcome button.
Progress appears in the main window. Choose **Account details** to inspect
a pending request. In Local mode and on Web, sign-in opens the account
dialog. In Web, including a NAS, container or other headless host, choose
**Open sign-in page** or copy the displayed link into your own browser. Missing host browser support
does not stop authorization polling. Opening the menu does not start sign-in. Compare the public code and the PC fingerprint
before authorizing the device. Explicit sign-in enables Gateway and phone
connections and preserves your configured Hub and other settings. The address
stays in configuration. Settings does not show or edit the server, Hub
address, Host Token, authentication mode, computer name, or pairing limits.

**Settings → Phone** shows account status, **Sign in**, and a switch for this
PC's connection. Opening Phone does not start sign-in. If a login result and
the configuration read-back are both unavailable, Phone offers **Reload
account settings** before allowing another login. An authorized account shows the public avatar from the server when that
address is a safe http(s) URL on `fofa.info`, `nosec.org`, `baimaohui.net`, or a subdomain of one of those roots. Any
other host is left unrequested. The image is loaded without sending a referrer.
If there is no address, or the picture cannot be loaded, the button shows the
account name's initial. **Signed in · PC offline** distinguishes
account authorization from the actual hub connection. A failed registration
keeps that sign-in and retries on its own. **Refresh account status** only
reads the current result. Stop, sign-out, and saving settings cancel the
pending retry. Local conversations remain usable without signing in.

The account menu and dialog show **Sign out** only after authorization.
Use **Cancel sign-in** while waiting for browser authorization or administrator
approval.
An authorized account can still sign out while this PC is offline.

**Account → Sign out** stops this PC's remote connections and confirms device
revocation before removing the corresponding local private credential. During
**Signing out of this PC…**, another login or logout cannot start. A failed
confirmation retains private credentials for **Retry sign-out**. An older
Gateway without device logout must be upgraded first. Successful sign-out preserves local
conversations, model configuration, device identity, and unrelated Hub
credentials. In FOFA mode on desktop, signing out from the menu returns you
to the welcome screen without opening account details. If it fails, retry
from the menu. If you started from account details, that panel closes on
success and stays open for retry on failure. Closing or reopening it does
not cancel the request. Signing out here does not sign out other devices
or the browser account.
**Cancel sign-in** stops the current attempt. If you cancel **Reconnect as a
new device**, the previous account stays signed in when its credential is
still available for this server. The PC reconnects automatically if enabled.
You can use **Sign out** immediately, even while it reconnects.

**Keep this computer awake** stays on by default so a plugged-in host does not
idle-sleep while a phone still expects it. Settings → Phone shows that switch
only after phone connection is enabled. **Bound phones** names each device by
the model the phone reports after it connects. A phone that is already bound
stays listed so it can be revoked. Settings → Phone does not show a pairing
QR. Sign in on the phone with the same account, then select this computer.

If an administrator deletes this PC or revokes its connection credential, use
**Reconnect as a new device** and confirm, then authorize in the browser
again. A revoked credential stays revoked. The existing local credential is
replaced only after the new authorization succeeds. If it asks you to retry
the previous login first, use **Sign in**. Do not create another device while
the earlier result is uncertain.

Anonymous pairing uses the configured Hub and an explicit
`remote.auth_mode` of `independent`. Settings does not show or edit those
fields. The default is `account`: this PC signs in instead of minting a Host
Token. An explicit `independent` value still mints its hidden Host Token
locally. A value this version does not understand is removed, written back as
`account`, and explained in a system dialog before the window opens. If
startup still cannot finish, that same dialog shows the error before the
process exits. A new account waits for
administrator approval. Approval alone does not authorize a device: return to
the browser confirmation and confirm it. An existing anonymous pairing moves
to account management when both devices sign in to the same account, matching
the complete Hub address and full PC public key.

Traffic starts on the hub as ciphertext and upgrades to UDP when punching
works. Conversations never enter the hub database. Keys are in
[remote](CONFIG.md#remote). Everything the phone itself does — inbox, files,
direct chat, updates — is in [mobile/README.md](../mobile/README.md).

Signed-in accounts use the server's **Web Search** and **Web Fetch** by
default. On Desktop, **Settings → Tools → Web tools run on** selects
**Automatic**, **This device**, or **Server cloud**. Automatic uses the
account after Gateway authorization and stays local while anonymous. A cloud
failure remains visible. New execution choices apply from the next turn. The
phone has its own two choices, saved by Gateway and account. LOCAL User
center shows them only after sign-in. See
[tools](CONFIG.md#tools) and the [phone guide](../mobile/README.md).

## Updates

Released macOS and Windows apps check for updates at launch and every six hours while
open. Returning to the window or reconnecting the network checks again when
due. Background failures stay quiet. A newer compatible installer shows an
update icon with a dot in the bottom-left navigation rail. Click it and choose
**Update and restart** to confirm. The app downloads and verifies the package,
replaces the installed `zwai.app` or `zwai.exe`, and reopens with the same data
directory. While checking, downloading,
installing, or restarting, the rail icon draws a circular progress ring
(indeterminate while preparing or when the installer size is unknown, a real
percentage arc during download, and a full ring during installation and
restart); clicking the icon opens a status popover with downloaded bytes and,
when known, a percentage. Errors highlight the rail icon in red and open a
compact popover with **Retry** and **Close**. **Retry** after installation
failure retries the confirmed version. A failed check retries the check.
**Menu → Check for updates** checks immediately and opens the popover. A launch-command failure restores the previous
app and leaves its window open. Two engines using different data directories
still share one installer lock for this app. A competing install reports busy.
Separate installations can update independently. Windows amd64 and arm64 builds are separate downloads,
`zwai-<version>-windows-<arch>.zip`. Extract the ZIP and double-click
`zwai.exe` with the app icon to open the desktop without an extra console.
The window needs the WebView2 runtime.

On Windows, a slow restart opens a countdown. You can minimize it while
the previous version exits. The new version opens automatically. After
30 seconds you can still wait or choose **Force stop and start new version**.
This can interrupt work in progress. The launcher checks that the old
engine saved its progress before it stops the process. If permission is
needed, Windows asks whether to allow a one-time helper to stop the old
engine. Choosing **No** leaves the update window open. You can wait or
click the button again. Choosing **Yes** gives only the helper administrator
rights. The new app and engine keep the launcher's original permissions.

If the old window stays open and asks you to finish restarting,
open the updated `zwai.exe` from its installation folder. If you started it
from the command line, reuse the same arguments.

When you confirm an update on a paired phone, the Mac or Windows app reopens
automatically. If an old window still has an update icon, opening it
checks whether the restart is already underway. Wait for the phone to
confirm completion before starting another update.

A read-only filesystem error mentioning `AppTranslocation` means the
running app is in a temporary location. This can happen on launch without
any manual file changes. If you need to recover from this error, quit
the app and open the installed copy in **Applications**.
If it's missing, use Finder to drag the extracted app into **Applications**
before opening it. Keep any newer installed copy. Then use **Menu → Check
for updates** again. Temporary copies skip automatic checks and explain
these steps on a manual check.

You can use the desktop app menu to check for updates before signing in,
even when the conversation list is collapsed. Chat still requires sign-in in
gateway mode.

With a compatible release of `zwai.app` or `zwai.exe`, you can also
[start an update from a paired phone](../mobile/README.md#paired-host-updates).
On the phone, select the computer, choose **Menu → Check this host for
updates** and confirm the computer name and version. Keep the computer awake.
The Mac or Windows app opens the same data directory after restarting.
On Windows, run the extracted executable in a writable local NTFS folder.
Older builds need a manual update to a compatible version first.

On Windows, **Menu → Check for updates** looks for the ZIP that matches the
running application. When an older release requires a manual update,
**Download ZIP** opens the official archive in the system browser. Extract it,
quit the app, then replace the old `zwai.exe` with the extracted file. An
unversioned development build shows a short neutral notice on manual check.

Android sideload builds offer **Update** on the phone and install from GitHub
Releases. iOS beta builds update through TestFlight. The app does not show
the GitHub update check there. See the [phone guide](../mobile/README.md) and
[release](RELEASE.md).

## Startup and a killed process

The desktop confirms an engine presence connection before loading its window
and keeps it while the native app is open, including page reloads. Reopening
as the old engine becomes idle waits for that holder to leave or be replaced,
including a new process at the same address, and checks its identity again.
If the held connection drops, the native app retries that engine within a
bounded recovery budget. If it cannot restore the connection, it records the
cause in the desktop log before closing. Native shutdown may terminate the
process without returning to the CLI.

A cold launch allows up to two minutes for local initialization after frontend
preparation and reports progress every ten seconds. Phone registration runs in
the background, so its network wait does not hold the window closed. Startup
errors show the current attempt's log and actual process failure.

The desktop and Web window can attach while unfinished work is restoring. PC
and phone show progress for the conversations with recovery work. Completed
conversations stay in the list and load history when opened. The first launch
after upgrading an older library may take longer while it builds the recovery
index. New work waits until recovery ends. Individual recovery failures leave a visible
failure count and the original Trace. Other work stays usable. Stop remains
available and is persisted before that conversation can resume. Goal editing
and its keyboard shortcuts pause during recovery. A refused goal edit stays
open with its text. Readiness never submits it automatically. The scheduler
starts after recovery.

Opening a newer or different build prepares the checkout frontend while the
old engine keeps serving, then requests a handoff and replaces the engine
within a 30-second handoff and listener budget. A frontend preparation error
leaves the old engine serving. Active and background sub-agents retain their
IDs, histories, unread messages, and confirmed results. A task does not become
completed because it was summarized. Questions and iteration-cap pauses still
wait for you. Checkpoint failures stop replacement with an explicit error. A
failed handoff keeps execution frozen and its checkpoints retryable. It does
not automatically resume unknown external operations. An older engine without
handoff support uses bounded event-based recovery. Its unsaved messages cannot
be reconstructed. A replacement that has already accepted handoff is not killed
by the old 30-second launch budget. The command-line detail is in
[desktop](CLI.md#zwai-desktop).

Kill the process, quit the window, or lose power mid-turn: the next start
continues every leftover conversation. Answers already on screen stay in the
model's context. Sub-agents that were still working restart under the same
ids. Queued follow-ups still wait to run after that turn. A file or shell tool
that was in flight is marked stopped. Pressing **Stop** is the one thing that
does not come back.

Conversations name themselves. The first message is a placeholder. After the
first reply a short title replaces it. A name you type is never overwritten.
Switch it off in Settings → Swarm, or pin a cheaper model under Settings →
Models.

## Other devices

On two computers signed in to the same Gateway account, open **Other devices**
and enable collaboration on each. Choose an online computer to browse its
projects, current or archived tasks, conversation history, and files. Load an
older message or transfer a file when needed. Files sent to this machine appear
in the collaboration inbox.

The manager in a conversation can use the same discovery and file operations.
This also works when you send the instruction from a paired phone. The manager
can save a proposed remote task in your conversation. Open **Desktop
delegations**, review the selected computer and the full task, and confirm
sending. The receiving computer uses its own model and workspace. The manual
desktop delegation form also accepts selected attachments.

## Other tasks on this PC

Managers can discover other active tasks on this PC with `list_tasks`, compare
actual workspaces, and negotiate through `send_task_message` and
`read_task_messages`. Messages show their source in desktop and paired-phone
conversations and remain in the event log when a recipient stops or restarts.
Peer messages render Markdown without activating links or loading images
from the other task.
Incoming messages stay visible when you collapse the work details or a
scheduled check finishes quietly.
Reading uses a saved cursor by default. Explicit cursors recover earlier
pages. The capability is advisory: wait for a peer's explicit agreement before
relying on file division or execution order. It does not lock resources, wake
idle tasks, interrupt work, answer a human pause, or grant new permissions.
See [F-135](FEATURES.md#f-135-independent-task-coordination).

## External MCP tools

Open **Settings → Tools** on Desktop or Web, then the **MCP** tab.
Built-in tools stay on the other tab, so the two lists are not one long
page. Add a local stdio command or a
remote Streamable HTTP/SSE server. Enter a display name and the connection.
The app assigns the id and leaves the name, command, arguments and URL as
typed. Save the connection, then choose **Test connection and list tools**. You can inspect a disabled server before enabling
it. A failed inspection stays visible and can be retried. The row uses one
colored mark for enabled or disabled, and another for the latest check.
Opening a tool highlights its input schema.

**Edit JSON** replaces the right-hand settings page with the document and
colors it as JSON while it is edited. Cancel or Apply returns to the
connection list. The text uses the
`mcpServers` object other clients use, so a document can be pasted there.
Entries in the text are added or updated. A connection that is not in the text
stays. Saved credential values are not shown; leave `env` and `headers` out to
keep them, or use `{}` to clear one map. A command written on one line is split
into the program and its arguments and is not run through a shell. The form is
still there for editing one connection.

**Direct load (%)** defaults to 5. While the tool definitions about to be
mounted stay within that percent of the model context window, each remote tool
is a function the model can call. Long server ids and remote names are shortened
in the registered function name and keep a hash suffix; a call that restores the
full spelling with the same hash still reaches that tool. `0` always keeps
catalog search. An unknown window uses the same token budget as automatic
compaction. Listing happens after a turn has started, so an unavailable server
does not hold up sending, and Stop cancels a list still in progress. A catalog
already saved for that connection is reused without connecting.

Above the percent, the server keeps two namespaced Agent tools, `list_tools`
and `call_tool`. Their descriptions include the tool names. Ask `list_tools`
with a query to find a name, then with that exact name for the full schema.
The description tells the model to query this catalog before a local command
or a direct API call. The server's title is not a reason to skip it.

Settings → Tools owns the server's enabled switch. The composer Tools menu lists
that server's remote tools and can switch each one off without disabling the
server. A tool switched off during a turn leaves the next request. Plan
mode's read-only toolset does not mount MCP tools.
The call is checked against the connected tool's schema before dispatch.
Missing required fields and clear type mismatches, including array elements,
appear in the tool record. The model can issue a corrected call in the same
turn, and other calls in the batch can finish.

When an MCP tool reports HTTP 429, the original tool keeps its error in the
transcript and Trace. The turn can continue with independent work. A Streamable
HTTP call deadline also permits independent work. Verify the remote outcome
before repeating a rate-limited or timed-out call.

A confirmed expired session is renewed once with the current saved credentials
for the same MCP connection. A failed renewal or another blocking MCP error
stops the task and offers a retry after the connection is repaired.
Keep secrets
in the write-only environment and header fields. Blank preserves the saved
map. `{}` clears it. Local commands run with the conversation workspace as
their working directory and retain the application's filesystem access. This
release supports MCP tools. Resources, prompts, and OAuth login are not
included. See [MCP](CONFIG.md#external-mcp-servers) and the
[MCP API](API.md#get-apimcp).

## Provider cloud tools

Settings → Models → open a provider, select **Responses**, and configure its
cloud tools JSON, for example `[{"type":"web_search"}]`. The endpoint and
model must support that API and tool. The default remains Chat Completions
with no cloud tools. Cloud calls run at the provider, coexist with local Agent
functions, and appear in the same turn's Trace. Web sources remain clickable
in answers. Paired phone sessions using the PC inherit its provider
configuration. Independent phone direct chat has its own configuration. See
[provider cloud tools](CONFIG.md#provider-cloud-tools).

Desktop and web command previews and file summaries show `./` for the current
task folder and `@/` for the shared project folder. These shortcuts apply only
to the display. Expand a command to read or copy its original text. Expand
a file edit to see the original path above the diff.

Desktop chat tool rows and the live activity summary use the interface language for known tool names. External tool names retain their published labels. Trace keeps the tool IDs. A successful wait shows **Completed**. Expand it to see worker results. Timeouts and failed waits have their own labels.

Desktop and Web Gateway tool cards show the tool title, any query description,
and the status together. An available failure diagnostic appears below them.
On failure, the cloud icon turns red against the standard card background and
border. For a recognized FOFA alias, the card uses the interface language for
the title and fills the query template with the public parameter value. A
tool with a parameter and no template shows the value itself. A tool without a
parameter, or a call without that value, has no query line. For other Gateway
tools, the card shows the public wording and inputs supplied by the Gateway.
Configured parameterless aliases (including account/audit tools and sub-agent
aliases) render title-and-status-only cards (plus any failure diagnostic)
without parameters or collapsible tool input. Trace retains the published
receipts.

When a third-party Gateway conversation delegates work, each child has its
own section in the conversation. Expand its thought to read the published
reasoning. The tools it used appear with their status, and its answer appears
as regular Markdown in the same section.

语音输入与朗读各有一个入口，位于「设置 → 模型 → 可选 AI 功能」。托管账号可以在抽屉中启用语音并调整网关允许的参数，模型与凭据由网关管理。开关保存后服务仍不可用时才显示「待配置」，保存过程中不会闪现。

在「语音朗读」中可分别设置中文和英文音色。选中文字后点「朗读」，会根据整段选区的主要语言选择音色。留空的语言音色跟随默认音色。

使用网关时，打开「设置 → 模型 → 语音朗读」，展开设置后选择音色。列表显示网关提供的名称和声音类型，未标注的音色可按 ID 选择。点击一行旁的「试听」，用刚选的音色播放示例。默认行按界面语言读样句，始终使用默认音色。中文和英文行按对应语言朗读。点击「停止」或切换到另一行试听即可中止播放。试听会调用当前语音服务。
