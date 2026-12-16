# Changelog

## 1.13.0

- Sound board: **⌨ Hotkeys in other apps** (an on/off switch, off by default; Windows). Play pads and control the live mic from a game, Discord, anything: **Ctrl+Alt+1–0** plays pads 1–10 of the open voice, **R** plays a random pad, **S** starts or stops auto-play, **L** goes live or stops, **M** mutes the live mic, **H** toggles hold music. Or use **Ctrl+Shift** instead, if another app already uses Ctrl+Alt. The setting is remembered.
- Live mic: **🔇 Mute** (your voice only; pads, hold music and accents still go out).

## 1.12.2

- Live mic: effect buttons right in the live panel (Robot, Demon, Monster, Orc, Goblin, Giant, Chipmunk, Alien, Ghost, Cyborg, Walkie-talkie, Radio, Phone, Megaphone, Cave, Retro). If the live voice has no effect, the panel says so (you sounded just like yourself).
- **🎧 Hear what they hear**: records 4 seconds of exactly what goes out and plays it back. While you talk your own head carries your real voice, which hides the effect, so this is the way to check.
- Live voices sound more like the presets: **Growl** (an octave below) now works live, and **Body** (bigger or smaller) is imitated live.

## 1.12.1

- The Sound board is shared with Mynah 1.10.0, which now has it too (🎛 Sound board and 🎙 Live mic in its new top bar). `ui/sfx.js` and `ui/sfx-live.js` are copied into Mynah's `board/` folder.

## 1.12.0

- **🎙 Live mic** on the Sound board: talk and hear yourself through a deck's effect in real time (pitch, shake, rasp, gate, enhance, gravel, robot, speakers, rooms, echo…). Pick the mic and where the sound goes. **● Record** keeps the clean mic sound in Your recordings, to play through any effect later.
  - **Use it as a microphone in other apps** (Discord, OBS, Zoom, games): install the free **VB-CABLE** virtual audio cable once (there's a link), pick it under **Send to**, and choose **CABLE Output** as the mic in the other app. **Hear myself too** keeps you in your headphones.
  - **🎵 Hold music**: mutes your mic and plays a looping tune to whoever's listening. It starts at a random point and fades in and out, and your mic fades back in afterwards. Use the built-in "please hold" tune or your own music file (it loops smoothly), with a volume slider.
  - **Pads play into the mic**: sounds you press (and auto-play) go to the call too.
  - **🗣 Accent**: you talk, the app writes down what you said (with Mynah) and says it again into the mic in a voice with another accent, about 1–2 seconds behind. Voices are Windows voices grouped by language (for an Indian accent, add **English (India)** in Windows Settings → Time & language → Speech: Heera, Ravi) or your own Mynah voices. You can also type a line to say it. It can go through the deck's effect.
- **🎙 Record a session**: the board walks you through every pad (grunt, laugh, yell…) one at a time and stops by itself when you go quiet. Then pick the session as the voice and every pad plays your real recordings, with effects, emotion, variation and Re-voice on top. Pads with no recording yet are dimmed.
- **Characters**: save everything on a deck (voice, emotion, age, variation, effect, enhance) by name, like "Orc captain", and load it into either deck. **Sound packs for several characters at once**, each in its own folder.
- **Emotion** (angry, scared, hurt, sad, tired, happy, smug, crazy, with **How much**) and **Age** (child to elderly) for any voice, including recordings.
- **Bend** (the pitch rises or falls across a sound, with shapes: straight, up then down, down then up, wavy) and **Shake** (a trembling voice).
- **Variation between takes**, set separately for pitch, length, intensity and effect.
- **🎯 Match a reference** (in Enhance): pick a recording of a voice you like and its tone and loudness are copied onto your takes, with a **Match** amount.
- 8 new sounds: **Attack, Oof, Knocked out, Huh?, Aha!, Ew, Yawn, Snore**.

## 1.11.0

- **Sound board: Enhance** (its own section in Effects, for Voice A and Voice B separately):
  - **Clean up** (noise reduction: learns the background hiss and takes it out), **Gate** (quiets the gaps between sounds), **De-ess** (tames sharp "s" and hiss).
  - **Bass**, **Mids** and **Treble** (±12 dB), **Warmth** (fuller, rounder, a touch of tape), **Punch** (a compressor: more present and even) and **Double** (a tight second take underneath: fuller).
  - **Even loudness**: every take at the same level, so a sound pack doesn't jump between quiet and loud.
  - **✨ Auto enhance**: one click for clean, warm, punchy and even. **Off** clears just the enhance settings.
  - Switching effect presets keeps your enhance settings.
- **🔗 Layer A + B**: every pad plays the sound from Voice A and Voice B mixed into one take, with **Balance** and **B starts** (up to 300 ms before or after A). Use it for a human yell over a monster growl, or two creatures at once. Auto-play and the takes list work with it too.

## 1.10.1

- Re-voicing on the Sound board needs Mynah 1.9.1 (Settings → Voice → Update Mynah).

## 1.10.0

- **Sound board: two voices, auto-play and a real voice changer**
  - **Voice A and Voice B**: two decks, each with its own voice, sliders and effect. Switch with the tabs at the top.
  - **▶ Start / ■ Stop** on each deck: it keeps playing random sounds (all, one group, or just the last pad you clicked), with **random effects** if you like (from subtle to wild), with a gap you set. The next sounds are made while one plays, so there's no waiting. Both decks can play at the same time. **🎚 Keep this effect** puts the effect you're hearing on the deck's sliders. Space starts or stops the open deck; Esc stops everything.
  - Every sound played lands in **Takes**, with **🎚 Use effect** and **💾 Save**.
  - **A real voice changer**: Pitch now keeps the voice natural (no chipmunk), **Body** makes the speaker bigger or smaller on its own, and **Speed** changes the pace without changing the pitch.
  - New effects: **Whisper**, **Growl** (an octave below, underneath), **Rasp**, **8-bit**, **Crowd** (up to 6 voices), **Distance**, **Breath in before**, places (**small room, bathroom, big hall, cave, cathedral, forest, metal tunnel**) and speakers (**phone call, radio, walkie-talkie, megaphone, helmet / mask, underwater, old record**).
  - **35 presets** in groups: Fantasy (orc, goblin, troll, dwarf, elf, giant, dragon, witch, wizard, fairy), Horror (zombie, ghost, demon, vampire, possessed, whispering spirit, monster), Sci-fi (robot, cyborg, alien, computer AI, space marine), Real world (walkie-talkie, phone call, radio, megaphone, far away, underwater, cave, big hall, bathroom, army) and Fun (chipmunk, retro 8-bit, slow motion, tiny), plus **🎲 Random**.
  - **🎙 Your recordings and files**: record yourself doing the grunt, laugh or yell, or drop in sound files, then play them through any effect. They're kept between sessions.
  - **Re-voice with Mynah** (needs Mynah 1.9.1): Mynah's voice changer turns any take, whether synth, recording or file, into one of your cloned voices. This is the most realistic option.
  - The built-in synth sounds more human: harder, brighter voices when it's intense, a natural pitch wander, and breath at the start and end of sounds.
  - Sound packs can use a different random effect for each take.
- Character voice effects in chat use the new voice changer too.

## 1.9.0

- **🎭 Sound board** (the 🎭 button at the top of the Chat page): grunts, strains, jumps, hurt and death cries, yells, battle cries, screams, roars, growls, laughs, evil laughs, chuckles, giggles, groans, moans, sighs, gasps, panting, coughs, sneezes, sniffs, hmm, hmph, shush, sobs and whimpers. Click a pad or press its key; every press is a new take.
  - **Built-in synth voice**: instant, works offline, no voice needed. Man, Woman, Kid, Old, Brute, Creature and Tiny, or set pitch, body size, roughness and breathiness yourself.
  - Or use your **🐦 Mynah voices** or **Windows voices** (they say the sound; with Chatterbox Turbo, laughs, sighs, gasps and coughs are real ones). Type anything for the voice to say, too.
  - **Intensity**, **length** and **variation** sliders (variation makes each take a little different, the way games need).
  - **Effects**: pitch, gravel, robot, warble, echo, reverb, tone, radio, backwards and volume, with presets (Orc, Goblin, Giant, Monster, Demon, Robot, Ghost, Alien, Radio, Cave, Chipmunk). Save your own effects.
  - **Save** any take as a WAV file, or **📦 make a sound pack**: several takes of each sound you pick, named like `my_game_grunt_01.wav`, in Documents\Game Voice Sounds.
- **Voice effects in chat**: give a character a voice effect (character editor → Voice effect, or Sound board → Use in chat), or put one on a voice for every chat. Replies are read aloud through it. (Saved audio files keep the plain voice.)
- **Game sounds in replies** (⚙ Chat options → Game sounds): characters can [grunt], [yell], [scream], [growl], [roar], [moan], [pant], [sob], [whimper], [giggle], [evil laugh], [battle cry]… with any voice, made by the Sound board. Turbo's sounds now also play with voices that can't make them. Click any sound chip in a reply to hear it.
- The app's window may start sounds by itself (no click needed first), so auto-read and sounds always play.

## 1.8.5

- **More natural reading aloud**:
  - Sentences no longer get cut in the wrong place ("3.5", "Dr. Smith", "e.g. this", "wait… what"). Very short sentences like "Sure!" are joined to the next one, so they don't sound clipped.
  - List items and headings each get a small stop instead of running together. A new paragraph gets a longer pause, and so does a change of speaker in a group chat.
  - Pauses follow the punctuation, the way a person reads: longer after a question or "…", shorter after a comma. Each line is loaded ahead of time, so there are no random gaps between them. Saved audio files use the same pauses.
  - Emojis aren't read out.
  - With **Mynah 1.5.5**, numbers, money, times, years and abbreviations are also spoken naturally ("$3.50" is read as "three dollars and fifty cents"), and every line is at the same volume.

## 1.8.4

- **Characters that stay in character**:
  - **Example lines**: a new field in the character editor. Write a few lines exactly the way the character talks. Showing works better than describing. The starter characters now come with some.
  - **Quick reminder**: a few words repeated quietly before every reply, so a character doesn't drift in long chats. If you leave it empty, it's taken from the instructions. In group chats it also repeats the [Name] format.
  - **Automatic redo**: if a reply says "as an AI…" or a group reply loses the character names, it's thrown away and redone once with a firmer reminder. A small note tells you when this happens.

## 1.8.3

- **No more silent "Starting voice…"**: while Mynah starts, you see what it's doing (for example "Downloading Chatterbox Turbo (first time only, about 2 GB)…") next to the voice menu and in Settings → Voice. Downloads get up to 30 minutes instead of 3.
- If Mynah's engine can't load, you're told why (with **Open Mynah's log**), and Mynah 1.5.2 falls back to Chatterbox so reading still works.

## 1.8.2

- **Fixed: updating didn't seem to restart into the new version.** The window that was open kept showing the old version (and "App not responding"), because the restarted app no longer recognised it. Now an open window reloads itself into the new version within a second or two. If no window comes back (for example it was closed to the tray), the new version opens one.
- Updates hand over more reliably: the old version frees its spot straight away, and the new one waits longer (asking the old one to close if it's slow) instead of giving up.
- Note: the very first update from an older version may still leave the old window behind. Just close it; the new version opens its own.

## 1.8.1

- **Mynah's voice engine is always in Settings → Voice** (it was hidden unless Mynah happened to be running). If Mynah isn't running, your pick is saved in Mynah's settings and it starts with it next time. If your Mynah is too old for Turbo, it says so and points to Update Mynah.
- **⑂ Branch** under any message: a new chat with everything up to that message, the same characters, voices, model and summary. The original chat isn't changed.
- **⋯ → New chat with the same characters**: start fresh with the same cast and voices (their opening messages included).

## 1.8.0

- **Real laughs, sighs and gasps**: with Mynah's **Chatterbox Turbo** engine, replies can include sounds: [laugh] [chuckle] [sigh] [gasp] [cough] [groan] [sniff] [shush] [clear throat]. Your cloned voice really laughs. The AI is told about them only while Turbo is on; written actions like *laughs* or (sighs) are turned into real sounds too. On screen they show as small chips (😄 laugh). Windows voices and other engines leave them out instead of reading them as words.
- **Pick Mynah's voice engine** in Settings → Voice: Chatterbox (best for Calm / Expressive / Very dramatic styles), Turbo (faster, with sounds) or Qwen3-TTS (needs its one-time install in Mynah). Needs Mynah 1.5.1.
- **Sounds** switch in ⚙ Chat options, if you'd rather not have them.

## 1.7.3

- **Chat stays at the bottom**: while a reply is written, and after it's done, the chat shows the end of the newest message. Scroll up to read something and it stays where you put it; scroll back down and it follows again.
- **⚙ Chat options** (top of the Chat page): reply length (Short / Medium / Long), actions and narration (Allow / Don't read aloud / Spoken words only, which also hides any *smiles* that slip through), creativity, plain text, no emoji, always reply in a language, and your own rules for every reply. Characters' instructions still apply; the Code page isn't affected.

## 1.7.2

- **Moods in scenes**: characters can say how a line is said, like `[Jack, angry]` or `[Mara, whispering]`. The mood shows next to the name and changes the voice: Mynah switches between Calm, Expressive and Very dramatic for that line; Windows voices change pitch and pace. Saved audio keeps the moods too.
- **Memory meter**: under the message box, see roughly how much of the model's working memory the chat fills. Past 75% you're offered **📝 Summarize older messages**: the AI writes a short note of the important parts (names, facts, where a story or task stands) and uses it instead of the old messages, which stay on screen. Turn on "Do this automatically" to have it happen by itself. Click the meter, or the summary line in the chat, to read, redo or forget the summary.

## 1.7.1

- **Group chats work as one scene**: the AI writes everyone's lines in one reply, each line tagged with the speaker's name in [brackets]. The app hides the brackets, shows each line under the character's name, and reads it in that character's voice. One request instead of one per character, so it's faster and the characters really talk to each other. **⏭ Keep talking** lets them carry on without you.
- **Fixed "stuck thinking"** with Auto-read on: answers no longer wait for a voice (like Mynah) to start. The text comes straight away and reading starts when the voice is ready.
- A character added to a chat gets a free voice of the same kind as the others (Windows voices stay Windows voices).
- Save audio for a scene switches voice line by line (with Mynah voices).

## 1.7.0

**Talking and listening** (needs [Mynah](https://github.com/kefirman9000/mynah) 1.4 for the 🎤 parts)
- **🎤 Talk**: hold the microphone button to talk and let go to send, or click once and it stops when you do. Your words are turned into text on this PC by Mynah.
- **🗣 Voice chat**: hands-free back-and-forth. Talk, hear the answer in your chosen voice, then it listens again.
- **Faster first words**: your Mynah voice is prepared as soon as you pick it, and the first sentence is spoken on its own so reading starts sooner.
- **Follow along**: the sentence being read is highlighted. While it reads, click any sentence to jump there (or Alt+click any time).
- **MP3**: Save audio now makes MP3 files (about 10 times smaller), or WAV if you prefer (Settings → Voice).
- **A voice per chat**: each chat remembers its own voice.
- **Graphics memory**: choose where Mynah runs (Settings → Voice): Auto steps aside when a big AI model needs the room, Graphics card, or Processor. There's also a Free memory button.

**Chat**
- **Group chats**: press 👥＋ to add more characters to a chat, each with **its own voice** (set in the bar under the top).
- **Characters**: give the AI a name, instructions it follows for the whole chat (who it is, how it talks, rules it always or never follows), an opening message, and its own model and voice. Comes with four starters, a template and tips. Pick one at the top of the chat, or ⋯ → Edit characters.
- **↻ Regenerate** the last answer, and **✎ Edit** any of your messages to get a new answer from there.
- **Search** every chat (words in titles and messages), **rename** chats (✎ in the list, or double-click the title), and **export** a chat as Markdown or print / save it as PDF (⋯ menu).
- **Pictures**: paste, drop or attach pictures for models that can see (👁 on the Models page).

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
