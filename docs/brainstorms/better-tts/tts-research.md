# List of potential TTS

Deep dive on the following in ./potentials/


1. ✅ https://huggingface.co/spaces/hexgrad/Kokoro-TTS
2. ✅ https://huggingface.co/Qwen/Qwen3-TTS-12Hz-0.6B-Base
3. 🚫 https://www.nemovideo.com/blog/gemini-3-1-flash-tts-pricing
4. 🚫 https://elevenlabs.io/pricing
5. ✅ https://github.com/index-tts/index-tts
6. ✅ https://github.com/resemble-ai/chatterbox
7. ✅ https://github.com/sparkaudio/spark-tts (I am not sure this is open source)
8. ✅ https://huggingface.co/fishaudio/s2-pro
9. ✅ https://huggingface.co/mistralai/Voxtral-4B-TTS-2603
10. ✅ https://github.com/snakers4/silero-models?
11. ✅ https://github.com/yl4579/StyleTTS2
12. 🚫 https://github.com/WhisperSpeech/WhisperSpeech
13. 🚫 https://github.com/CorentinJ/Real-Time-Voice-Cloning
14. ✅ https://github.com/2noise/ChatTTS
15. ✅ https://github.com/canopyai/Orpheus-TTS
16. 🚫 https://github.com/SesameAILabs/csm
17. ✅ https://github.com/samuel-vitorino/sopro
18. 🚫 https://github.com/moonshine-ai/moonshine
19. ✅ https://github.com/OHF-Voice/piper1-gpl
20. ✅ https://github.com/k2-fsa/OmniVoice

Good, because at this point you’ve basically done the hard part: you’ve surveyed most of the *actual modern open TTS landscape*. The signal is now clearer than it looks.

Below is a **practical architecture for a local macOS (M1) Go podcast creator**, based on what actually works in reality, not hype.

---

# 🧱 1. First principle: split the system into layers

Almost every model you evaluated falls into one of these roles:

## 🎯 Layer A — “Always works” baseline voice (production safety)

These are boring but essential.

### Best choices from your list:

* **Piper**
* **Sopro**

### Role:

* fallback engine
* offline mode
* guaranteed output
* fast batch narration

### Why this layer matters:

Even the best TTS models:

* crash
* drift
* hallucinate
* are slow or unstable on long text

👉 This layer ensures your app never fails.

---

## 🎭 Layer B — “Good narration” engine (main production voice today)

These are your *realistic podcast engines on M1*:

### Best candidates:

* **Chatterbox**
* **Fish S2 Pro (if optimized/quantized)**
* **Orpheus-TTS (if you accept instability)**
* **Spark-TTS (medium complexity, decent control)**

### Role:

This is your:

> “main voice of the podcast”

### What they are good at:

* decent natural prosody
* voice cloning
* expressive enough narration
* modern architecture

### Tradeoff:

* require Python service layer
* not Go-native
* require tuning

---

## 🎬 Layer C — “Creative / expressive layer” (optional enhancement)

These are NOT stable engines. They are style tools.

### Includes:

* ChatTTS
* IndexTTS
* Voxtral 4B
* OmniVoice
* WhisperSpeech

### Role:

* dialogue segments
* intros/outros
* experimental narration styles
* multilingual expansion

### Important truth:

These models are:

> impressive but operationally heavy

You do NOT want them as your core pipeline.

---

## ⚙️ 2. What actually runs well on M1 (real constraint reality)

Let’s be blunt about Apple Silicon:

### Works well locally:

* Piper
* Sopro
* (some) Chatterbox quantized
* Kokoro-class small models

### Works but needs pain:

* Fish S2 Pro
* Orpheus
* Spark-TTS

### Not realistic locally (without serious infra):

* OmniVoice (full)
* Voxtral 4B
* IndexTTS full setup
* WhisperSpeech full pipeline

---

# 🧠 3. Recommended actual architecture (Go-first design)

This is what you should build:

---

## 🟦 Go App (your core system)

Handles:

* podcast script generation
* segmentation
* scheduling
* UI
* file management
* orchestration

👉 Go does NOT run TTS directly.

---

## 🟩 Local TTS Service Layer (Python or subprocess)

Run as a local daemon:

```
localhost:xxxx/tts
```

It wraps:

* Chatterbox (primary engine)
* Piper (fallback)
* optional Fish S2 / Orpheus

---

## 🟨 Routing logic (important)

Your Go app decides:

### If “high quality needed”:

→ Chatterbox (or Fish S2 if available)

### If “fast preview”:

→ Piper / Sopro

### If “experimental voice style”:

→ Orpheus / ChatTTS

---

## 🟧 Output layer

Everything becomes:

* WAV chunks
* concatenated audio segments
* post-processed normalization

Use:

* ffmpeg (important, don’t reinvent this)

---

# 🎙️ 4. What your podcast pipeline should actually do

Instead of “text → speech”, think:

## Step 1: Script segmentation

Split into:

* intro
* sections
* transitions
* quotes
* outro

---

## Step 2: Voice assignment

Example:

* host voice → Chatterbox
* emphasis segments → Orpheus
* fallback → Piper

---

## Step 3: TTS generation per segment

Parallelize generation.

---

## Step 4: Audio assembly

* normalize loudness
* add pauses
* optionally add music bed

---

## Step 5: export podcast file

---

# 🧩 5. What you should ignore (important)

These are **not worth building your system around**:

* Real-Time Voice Cloning (obsolete)
* Silero (too outdated for quality target)
* StyleTTS2 (research-grade, not production-ready on M1)
* WhisperSpeech (too heavy pipeline)
* OmniVoice (infra too heavy)
* Moonshine (not TTS at all)

---

# 🧭 6. The real strategic insight

You are not choosing “the best TTS model”.

You are choosing:

> “Which model becomes my production engine vs fallback vs experimental layer”

---

# 🏁 Final recommended stack (clean version)

## 🥇 Primary (best balance today)

* **Chatterbox**

## 🥈 Secondary (fast fallback)

* **pocket-tts**

## 🥉 Experimental / future upgrades

* Orpheus-TTS
* Fish S2 Pro
* Spark-TTS

---

# 💡 One last important truth

No current open-source model you reviewed is:

> “ElevenLabs-quality + fully local + stable + M1 optimized + Go-native”

So the winning strategy is:

> **hybrid system design, not single-model selection**

---


