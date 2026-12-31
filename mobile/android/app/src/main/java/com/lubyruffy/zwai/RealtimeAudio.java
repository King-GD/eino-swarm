package com.lubyruffy.zwai;

import android.annotation.SuppressLint;
import android.content.Context;
import android.media.AudioAttributes;
import android.media.AudioFormat;
import android.media.AudioManager;
import android.media.AudioRecord;
import android.media.AudioTrack;
import android.media.MediaRecorder;
import android.media.audiofx.AcousticEchoCanceler;
import android.os.Process;
import android.os.SystemClock;
import android.util.Base64;
import java.util.ArrayDeque;
import java.util.Arrays;

/** Independent capture and playback clocks. The interrupt lock never waits
 * on a blocking write or a microphone read. */
final class RealtimeAudio {
    interface Listener {
        void captured(String base64, double level);
        void failed(String reason);
    }

    private static final int RATE = 24000, CHUNK = RATE / 10;
    private static final int PCM = AudioFormat.ENCODING_PCM_16BIT;
    private final AudioManager manager;
    private final Listener listener;
    private final ArrayDeque<byte[]> queue = new ArrayDeque<>();
    private final Object playback = new Object();
    private final int oldMode;
    private AudioRecord recorder;
    private AcousticEchoCanceler echo;
    private AudioTrack track;
    private volatile boolean running, muted;
    private int queuedBytes, offset;
    private long submitted;

    RealtimeAudio(Context context, Listener listener) {
        this.manager = (AudioManager) context.getSystemService(Context.AUDIO_SERVICE);
        this.listener = listener;
        oldMode = manager.getMode();
    }

    @SuppressLint("MissingPermission") // Checked by RealtimePlugin immediately before connect.
    void start() {
        manager.setMode(AudioManager.MODE_IN_COMMUNICATION);
        int inputRate = 48000;
        int input = AudioFormat.CHANNEL_IN_MONO;
        if (AudioRecord.getMinBufferSize(inputRate, input, PCM) < 1) inputRate = RATE;
        int min = AudioRecord.getMinBufferSize(inputRate, input, PCM);
        recorder = new AudioRecord(MediaRecorder.AudioSource.VOICE_COMMUNICATION, inputRate, input,
            PCM, Math.max(min * 2, inputRate));
        if (recorder.getState() != AudioRecord.STATE_INITIALIZED) throw new IllegalStateException();
        if (AcousticEchoCanceler.isAvailable()) {
            echo = AcousticEchoCanceler.create(recorder.getAudioSessionId());
            if (echo != null) echo.setEnabled(true);
        }
        int output = AudioFormat.CHANNEL_OUT_MONO;
        track = new AudioTrack.Builder()
            .setAudioAttributes(new AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_VOICE_COMMUNICATION)
                .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH).build())
            .setAudioFormat(new AudioFormat.Builder().setEncoding(PCM).setSampleRate(RATE).setChannelMask(output).build())
            .setTransferMode(AudioTrack.MODE_STREAM)
            .setBufferSizeInBytes(Math.max(CHUNK * 2, AudioTrack.getMinBufferSize(RATE, output, PCM) * 2))
            .build();
        recorder.startRecording();
        if (recorder.getRecordingState() != AudioRecord.RECORDSTATE_RECORDING) throw new IllegalStateException();
        track.play();
        running = true;
        final int ratio = inputRate / RATE;
        new Thread(() -> record(ratio), "call-microphone").start();
        new Thread(this::play, "call-speaker").start();
    }

    private void record(int ratio) {
        Process.setThreadPriority(Process.THREAD_PRIORITY_AUDIO);
        short[] raw = new short[CHUNK * ratio];
        byte[] pcm = new byte[CHUNK * 2];
        try {
            while (running) {
                int filled = 0;
                boolean silent = muted;
                while (filled < raw.length && running) {
                    int n = recorder.read(raw, filled, raw.length - filled, AudioRecord.READ_BLOCKING);
                    if (n <= 0) throw new IllegalStateException();
                    filled += n;
                    silent |= muted;
                }
                if (!running) break;
                double power = 0;
                if (silent) Arrays.fill(pcm, (byte) 0);
                else for (int i = 0; i < CHUNK; i++) {
                    int value = ratio == 2 ? (raw[i * 2] + raw[i * 2 + 1]) / 2 : raw[i];
                    pcm[2 * i] = (byte) value;
                    pcm[2 * i + 1] = (byte) (value >> 8);
                    power += (double) value * value;
                }
                listener.captured(Base64.encodeToString(pcm, Base64.NO_WRAP),
                    Math.min(1, Math.sqrt(power / CHUNK) / 6553.6));
            }
        } catch (RuntimeException ex) {
            if (running) listener.failed("microphone");
        }
    }

    private void play() {
        Process.setThreadPriority(Process.THREAD_PRIORITY_AUDIO);
        try {
            while (running) {
                synchronized (playback) {
                    if (!running) return;
                    byte[] bytes = queue.peek();
                    if (bytes != null) {
                        int n = track.write(bytes, offset, Math.min(960, bytes.length - offset), AudioTrack.WRITE_NON_BLOCKING);
                        if (n < 0) throw new IllegalStateException();
                        offset += n;
                        queuedBytes -= n;
                        submitted += n / 2;
                        if (offset == bytes.length) {
                            queue.remove();
                            offset = 0;
                        }
                    }
                }
                SystemClock.sleep(6);
            }
        } catch (RuntimeException ex) {
            if (running) listener.failed("device");
        }
    }

    void enqueue(String data) {
        byte[] bytes = Base64.decode(data, Base64.NO_WRAP);
        synchronized (playback) {
            if (!running || bytes.length == 0 || (bytes.length & 1) != 0 || queuedBytes + bytes.length > RATE * 12) {
                listener.failed("slow");
                return;
            }
            queuedBytes += bytes.length;
            queue.add(bytes);
        }
    }

    boolean speaking() {
        synchronized (playback) {
            return running && (!queue.isEmpty() || submitted > (track.getPlaybackHeadPosition() & 0xffffffffL));
        }
    }

    void mute(boolean value) { muted = value; }

    void interrupt() {
        synchronized (playback) {
            queue.clear();
            queuedBytes = offset = 0;
            submitted = 0;
            if (!running) return;
            track.pause();
            track.flush();
            track.play();
        }
    }

    void close() {
        running = false;
        if (recorder != null) {
            try { recorder.stop(); } catch (RuntimeException ignored) {}
            recorder.release();
        }
        if (echo != null) echo.release();
        synchronized (playback) {
            queue.clear();
            if (track != null) {
                try { track.pause(); track.flush(); } catch (RuntimeException ignored) {}
                track.release();
            }
        }
        if (manager.getMode() == AudioManager.MODE_IN_COMMUNICATION) manager.setMode(oldMode);
    }
}
