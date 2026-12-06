# Changelog

## 1.6.3

- **Chat opens where you left off**: the Chat page reopens the chat you had open last (or your newest chat), scrolled to the latest message. Picking a chat from the list, or coming back to the Chat page, also jumps to the end.

## 1.6.2

- **Update.bat no longer trips antivirus**: it now just starts the app with `--update`, and the app updates itself (download, checksum check, swap, restart) the same way the Update button does.
- `LocalAICodingManager.exe --update` checks for a new version right away and installs it.

## 1.6.1

- **Opening a newer version now takes over**: if an older version is still running (for example in the tray), the new one closes it and updates the installed copy, instead of just showing the old window.
- **Updates are found sooner**: the app checks every 3 hours, and again whenever you open its window if the last check was over 30 minutes ago.

## 1.6.0

- **Chat models**: the Models page now offers models picked for chatting and writing (Qwen 3.8, Gemma 4, Mistral Small 3.2 and more), alongside the coding ones, with a "Best for your PC" pick for each.
- **Uncensored models**: community versions with refusals removed (Qwen 3.8, Qwen 3.6, Gemma 4, Qwen 3.5 "Rana", Dolphin 3).
- **Read aloud**: press 🔊 Read aloud under any chat reply, or turn on Auto-read to hear replies as they're written. Use Windows voices, or your own cloned voices from [Mynah](https://github.com/kefirman9000/mynah) (🐦). The app finds Mynah, starts it in the background when needed, and lets it close after 30 idle minutes.
- **Save audio**: 💾 saves a reply as a WAV file in Documents\AI Chat Audio.
- **Settings → Voice**: Mynah status, your voices, speaking style, speed, and an **Update Mynah** button.
- **Filters**: show Chat or Coding models, Standard or Uncensored, and narrow by "Thinks", "Sees pictures", "Works on files", "Small & quick" or "Runs well here". Your filters are remembered.

## 1.5.0

- **Updates from GitHub**: the app checks for new versions and updates itself in a few seconds (Settings → Updates). Never in offline mode.
- **Test bench**: give your models the same coding jobs (FPV drone sim, to-do app, Python tool, fixing bugs, adding a feature, writing tests), with automatic scoring.
- **Live thinking**: watch reasoning models think ("Thinking… 7s"), folding into "Thought for 12s".
- **Contained projects**: temp files, caches and installs stay inside the project; Python packages go into the project's own .venv. Optional "Locked" mode on Windows.
- **Undo covers everything**: whole-project snapshots, so changes made by commands are undone too.
- **Auto-check**: syntax and page checks after every change, with errors handed back to the assistant to fix.
- **Page errors** from the preview, with an "Ask the assistant to fix this" button.
- **No runaway programs**: commands and everything they start are stopped together.
- **Code map**, **delete/move tools**, **Fast memory** (flash attention + 8-bit cache), memory meter, nicer formatting (tables, highlighted code), and smarter handling of small models.
