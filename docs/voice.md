# Voice input and playback

Run `make bootstrap` and `make start-voice` on a development machine with a C++ compiler. The first run downloads pinned [whisper.cpp source](https://github.com/ggml-org/whisper.cpp/tree/v1.9.6) and [tiny.en weights](https://huggingface.co/ggerganov/whisper.cpp/blob/main/ggml-tiny.en.bin), verifies both SHA-256 digests and builds a CPU-only binary. When CMake is missing the installer adds it to a local Python virtual environment. Later you can use `make start` to run without voice. No cloud speech key is used.

1. Click the microphone next to a goal or message. Only **Start recording** requests microphone access.
2. Watch the live caption. Click **Finish recording**, or let recording end after 25 seconds. Cancel at any time to discard the draft.
3. Edit the transcript, then choose **Use transcript**. It goes to the text box. Review and submit it like typed text. Use the dedicated pause or stop controls to interrupt a running mission.
4. **Read aloud** appears on supported browsers with an installed English voice that reports local playback. Click again to interrupt.

## Operator controls

Both `ISA_VOICE_BIN` and `ISA_VOICE_MODEL` must point to absolute, trusted, read-only files. In a connected deployment also set `"voice": true` only for workspaces that approve transcription on your server. Configure an HTTPS origin and a reachable private IPv4 UDP path between browsers and the service. Test the direct path before enabling it. This version has no relay for clients behind restrictive NAT. The demo binds voice to loopback. Keep the primary text path available.

The browser sends mono 16 kHz PCM over an ordered WebRTC data channel. The server accepts one channel per authenticated browser principal and at most four concurrent sessions per process. Offers require a same-origin session. The server checks authorization during the session and before returning captions. It caps audio at 30 seconds, terminates the connection after 55 seconds and feeds a WAV stream to the local executable over stdin with an empty credential environment. The harness writes neither audio nor provisional transcripts to its database, logs or files. The approved text follows ordinary mission visibility and retention after submission. Disable external request-body logging, core dumps and unauthorized access to host memory in deployment.

Browser tests use a generated tone and the waveform validator in `scripts/test-transcriber`. This fixture is passed to the test process explicitly. It is never a fallback for speech recognition. Capture quality depends on the device and model. Keep the review step even if recognition seems reliable.

## Speak a request through a real local model

On Apple Silicon, run the [setup](../README.md#run-locally), install Playwright Chromium with `cd web && npx playwright install chromium && cd ..` and run `make pilot-voice`. Use an installed local Samantha voice. The first run can fetch the model, runner and pinned speech recognition dependencies.

The rehearsal synthesizes two fixed sentences with the macOS speech tools into a temporary directory. Chromium replaces the capture source with that audio. The test never requests the machine’s microphone. Both sentences go through the ordinary capture worklet, WebRTC channel, authenticated relay and local Whisper recognizer. The trial uses a disposable database, synthetic data and a team-only thread.

1. Dictate “Make onboarding better.” Verify a provisional caption and an untouched composer. Wait for the audio track to end and inspect the transcription. The trial rejects a different word sequence. It only permits capitalization and final punctuation edits before accepting a draft.
2. Check that the draft created no mission. Review the on-device settings and start the checked mission once. Require the exact selected patch and a passing protected verdict.
3. Dictate “What assumption guided the plan?” Verify that the draft alone did not send a question. Send it and match the answer against the recorded alternative. Compare ledger, model turns, checks and delivery effects before and after the question.

In the first complete run the recognizer preserved both sentences, including punctuation. The on-device team used 16 calls and delivered a change from 78/84 to 84/84 checks. A second run with a rebuilt recognizer took 14 calls and reproduced the same two transcripts and test counts. The answers took no extra model turn. Publication was simulated. This tests the software path on clear synthesized English. It does not evaluate speakers, background noise, microphone hardware or playback.

Browser and CLI observations stay in a private `.local/pilot-*` directory. The test removes its generated sound files, configuration, local access credentials and database on normal exit.
