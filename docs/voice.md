# Voice input and playback

Run `make bootstrap` and `make start-voice` on a development machine with a C++ compiler. The first run downloads pinned [whisper.cpp source](https://github.com/ggml-org/whisper.cpp/tree/v1.9.6) and [tiny.en weights](https://huggingface.co/ggerganov/whisper.cpp/blob/main/ggml-tiny.en.bin), verifies both SHA-256 digests and builds a CPU-only binary. When CMake is missing the installer adds it to a local Python virtual environment. Later you can use `make start` to run without voice. No cloud speech key is used.

1. Click the microphone next to a goal or message. Only **Start recording** requests microphone access.
2. Watch the live caption. Click **Finish recording**, or let recording end after 25 seconds. Cancel at any time to discard the draft.
3. Edit the transcript, then choose **Use transcript**. It goes to the text box. Review and submit it like typed text. For a quick interruption, use the mission header’s **Pause** or **Stop** button.
4. **Read aloud** appears on supported browsers with an installed English voice that reports local playback. Click again to interrupt.

## Pause from the conversation

While the mission runs or publishes, an owner or admin can use the microphone beside **Question for the lead**. Say “Please pause this mission” and finish the recording. Review the final text. Select **Pause mission** in the recorder to close admission and recall active work. Confirm the paused state on the mission. If confirmation fails, check the current status and use the header control if needed. Review any open external effects before resuming. Pausing cannot recall writes already accepted by another service.

- The final phrase can also be “Pause this mission” or “Put this mission on hold”. Matching ignores case, outer whitespace and one terminal period or exclamation mark. Editing the transcript removes the offer. **Use transcript** always inserts a draft.
- No caption, model, voice sample, “yes” or timeout executes a command. Dictation never approves, raises a limit, resumes or stops a mission. Closing the recorder or leaving the page discards the offer. Leaving the tab ends capture. The lead never receives a confirmed pause as a message. The previous unsent question stays in place.
- Confirmation sends `{"action":"pause","currentOnly":true,"revision":R,"generation":G}` with the signed-in view and a fresh command key. The server checks authorization and compares both numbers inside the write transaction, before signalling any worker. A stale page cannot use this confirmation against a resumed or revised run. The ordinary emergency buttons can still interrupt work from an old view.
- The event records a pause by the session principal with the version check. It makes no claim about the speaker’s identity. The phrase points to the control and confers no authority.

### Why there is a separate confirmation

On macOS, `make voice-phrases` uses Samantha, Daniel and Karen at 130, 150 and 180 words per minute. It feeds synthetic, single-channel 16 kHz audio to the pinned CPU recognizer with a 160 ms lead and silence to 4.5 seconds. The command reports exact text and matches for each phrase. No live microphone, customer data or mission is involved.

In the first probes, “Pause this mission.” matched in six of nine samples. The two longer requests matched in nine of nine each. **All 18 questions with the same words as the longer requests also matched.** The recognizer replaced the question marks with periods. These small synthetic examples demonstrate why relying on punctuation alone fails. They cannot estimate recognition rates in a real workplace.

## Operator controls

Both `ENSEMBLE_VOICE_BIN` and `ENSEMBLE_VOICE_MODEL` must point to absolute, trusted, read-only files. In a connected deployment also set `"voice": true` only for workspaces that approve transcription on your server. Configure an HTTPS origin and a reachable private IPv4 UDP path between browsers and the service. Test the direct path before enabling it. This version has no relay for clients behind restrictive NAT. The demo binds voice to loopback. Keep the primary text path available.

The browser sends mono 16 kHz PCM over an ordered WebRTC data channel. The server accepts one channel per authenticated browser principal and at most four concurrent sessions per process. Offers require a same-origin session. The server checks authorization during the session and before returning captions. It caps audio at 30 seconds, terminates the connection after 55 seconds and feeds a WAV stream to the local executable over stdin with an empty credential environment. Ensemble writes neither audio nor provisional transcripts to its database, logs or files. The approved text follows ordinary mission visibility and retention after submission. Disable external request-body logging, core dumps and unauthorized access to host memory in deployment.

Browser tests use a generated tone and the waveform validator in `scripts/test-transcriber`. This fixture is passed to the test process explicitly. It is never a fallback for speech recognition. Capture quality depends on the device and model. Keep the review step even if recognition seems reliable.

## Speak a request through a real local model

On Apple Silicon, run the [setup](../README.md#run-locally), install Playwright Chromium with `cd web && npx playwright install chromium && cd ..` and run `make pilot-voice`. Use an installed local Samantha voice. The first run can fetch the model, runner and pinned speech recognition dependencies.

The rehearsal synthesizes three fixed sentences with the macOS speech tools into a temporary directory. Chromium replaces the capture source with that audio. The test never requests the machine’s microphone. All three go through the ordinary capture worklet, WebRTC channel, authenticated relay and local Whisper recognizer. The trial uses a disposable database, synthetic data and a team-only thread.

1. Dictate “Make onboarding better.” Verify a provisional caption and an untouched composer. Wait for the audio track to end and inspect the transcription. The trial rejects a different word sequence. It only permits capitalization and final punctuation edits before accepting a draft.
2. Check that the draft created no mission. Review the on-device settings and start the checked mission once. Require the exact selected patch and a passing protected verdict.
3. Dictate “What assumption guided the plan?” Verify that the draft alone did not send a question. Send it and match the answer against the recorded alternative. Compare ledger, model turns, checks and delivery effects before and after the question.
4. Start a separate scripted mission with a four-second step delay. Dictate “Please pause this mission.” Check that the partial caption and final transcript send nothing. Confirm once, inspect the paused generation, verify the draft survived and resume with the ordinary button. Require delivery on the first revision.

In the original two-sentence trial the recognizer preserved both sentences, including punctuation. The on-device team used 16 calls and delivered a change from 78/84 to 84/84 checks. A second run with a rebuilt recognizer took 14 calls and reproduced the same two transcripts and test counts. The answers took no extra model turn. Publication was simulated. This tests the software path on clear synthesized English. It does not evaluate speakers, background noise, microphone hardware or playback.

The expanded trial initially reached a real pause and resume, then failed a test assertion that expected zero receipts for a scripted mission. The corrected test requires exactly four confirmed `local://` references, no GitHub grant, zero cost and no lead question in that mission. A second attempt transcribed “May conboarding better” and stopped before launch. The synthetic source now runs at 16 kHz with 500 ms before speech. Two consecutive runs recognized all three sentences. Each Qwen run used 16 calls and went from 78/84 to 84/84 checks. The scripted run paused in generation two, resumed in generation three and delivered on revision one. These results cover a synthetic voice on one machine.

Browser and CLI observations stay in a private `.local/pilot-*` directory. The test removes its generated sound files, configuration, local access credentials and database on normal exit.
