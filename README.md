# Local AI Coding Manager (llmanager)

A Windows desktop app that sets up, runs and manages a local AI coding assistant on top of
[Ollama](https://ollama.com). Everything runs on your own computer: no account, no cloud.

**Download:** get `LocalAICodingManager.exe` from the [latest release](https://github.com/kefirman9000/llmanager/releases/latest),
double-click it and press **Set everything up for me**. After that the app keeps itself up to date.

## What it does

- **One-click setup**: installs Ollama, picks a model that fits your PC, downloads it, and sets a large enough working memory.
- **Chat**: a chat window like Claude or ChatGPT on your local model, with **live thinking** for reasoning models (marked 🧠): "Thinking… 7s", then "Thought for 12s" you can open.
  - **Characters** (and **group chats** with several characters, each with their own voice) with their own instructions, opening message, model and voice; **regenerate** and **edit**; **search**, rename and export chats (Markdown or PDF); **pictures** for models that can see.
  - **🎭 Sound board**: grunts, laughs, yells, screams, moans… for games, from a built-in synth voice or your own voices, with effects (orc, robot, ghost, radio, cave…), saved as WAV files or whole sound packs. The same effects work on characters' voices, and replies can use [grunt] [yell] [scream]… tags. Two voice decks with auto-play, a live mic (also usable as a microphone in other apps with VB-CABLE, with hold music and accents), recorded sessions, characters, emotions and more.
  - **Read aloud** (with the sentence highlighted; click to jump), **Save audio** (MP3), **🎤 hold to talk** and hands-free **🗣 voice chat**, with Windows voices or your own cloned voices from [Mynah](https://github.com/kefirman9000/mynah) 1.4+ (found automatically, started in the background when needed, steps aside when a big model needs the graphics memory; Settings → Voice has an Update Mynah button).
- **Code (built-in assistant)**: works on a project folder. It reads, searches, edits, creates, moves and deletes files, and runs commands. Changes and commands wait for your OK (or let it work freely).
  - **Code map** of your functions and classes, so it finds the right place quickly.
  - **Auto-check**: after it changes files, quick offline checks (Python, JavaScript, TypeScript, Go, shell, JSON, scripts inside web pages) plus opening changed pages in a hidden browser. Errors go straight back to the assistant to fix.
  - **Plan first**, **project notes** (and AGENTS.md), **Esc** to stop, a working-memory meter, and automatic shortening of old output so long sessions keep working.
- **Workspace**: file panel, file viewer and editor, and a live preview for web pages. Pages in the preview report their errors, with an **Ask the assistant to fix this** button.
- **Undo everything**: the whole project is snapshotted before each request, so Undo also reverts what commands changed.
- **Contained projects**: temp files, caches and "global" installs go into a hidden `.sandbox` folder in the project; Python packages go into the project's own `.venv`; commands that reach outside the folder ask first. **Locked** mode refuses them and, on Windows, stops commands writing anywhere outside the project.
- **No runaway programs**: every command runs in its own Windows job; anything it starts is stopped with it.
- **Safety guard**: dangerous commands are never run; risky ones always ask. Password and key files are hidden from the assistant. Protected files per project.
- **Run button**, **Activity log**, **saved sessions**, **Storage** page with cleanup.
- **Test bench**: run your models through the same coding jobs and get a score table, with each job's files and a "Try it" preview.
- **Models** for coding and for chat (including uncensored ones), with filters, rated for your hardware, **Health** checks with one-click fixes, **Fast memory** (flash attention + 8-bit cache), **Offline mode**, tray icon, and OpenCode as an alternative.

## Updates

The app checks this repository's latest release when it starts and twice a day (turn it off under
Settings → Updates; it never checks in offline mode). **Update now** downloads the new
`LocalAICodingManager.exe`, checks it against the `.sha256` file published with the release, swaps it
in and restarts. Your projects, chats and settings are kept, and the previous version is kept as
`.old` until the next start.

If the app ever doesn't offer an update, double-click **`Update.bat`** (it's in the Windows zip and in this
repository). It just starts the app with `--update`: the app checks GitHub right away, downloads and
checks the new version, swaps it in and restarts. (You can also run `LocalAICodingManager.exe --update`.)

### Publishing a release

1. Change the version in `main.go` (`var appVersion = "1.5.1"`).
2. Add a section for it to `CHANGELOG.md` (`## 1.5.1`, then the notes).
3. Commit and push to `main`.

The **Release** workflow sees the new version, runs the tests, builds `LocalAICodingManager.exe`,
and publishes release `v1.5.1` with the exe, its checksum and the changelog notes. Every copy of the
app then offers the update. Pushes that don't change the version don't make a release. You can also
push a `v*` tag, or run the workflow by hand from the Actions tab.

## Building

Requires Go 1.24+. Standard library only.

```
build.bat     (on Windows)
./build.sh    (on Linux/macOS, cross-compiles the Windows exe)
go test ./...
```

To work on the UI from Linux, run `go run . --no-window` with Ollama (or a stand-in) on port 11434 and
open http://127.0.0.1:47821/.

## How it works

- Single Go executable, UI embedded as HTML and shown in a chromeless Microsoft Edge app window, served on `127.0.0.1` with a per-session token and Host-header check.
- Settings and data live in `%LOCALAPPDATA%\LocalAICodingManager`; when installed, the app lives in `%LOCALAPPDATA%\Programs\LocalAICodingManager`.
- OpenCode is connected to Ollama through `OPENCODE_CONFIG_CONTENT`; your own `opencode.json` is never modified.
