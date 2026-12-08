package com.lubyruffy.zwai;

import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;

final class PairlinkLANFrame {
  static final int MAX_SIZE = 65512;
  static final int MAX_ENCODED_SIZE = ((MAX_SIZE + 2) / 3) * 4;

  private PairlinkLANFrame() {}

  static boolean validSize(int length) {
    return length > 0 && length <= MAX_SIZE;
  }

  static byte[] read(DataInputStream stream) throws IOException {
    int length = stream.readInt();
    if (!validSize(length)) throw new IOException("lan_frame_invalid");
    byte[] payload = new byte[length];
    stream.readFully(payload);
    return payload;
  }

  static void write(DataOutputStream stream, byte[] payload) throws IOException {
    if (!validSize(payload.length)) throw new IOException("lan_frame_invalid");
    stream.writeInt(payload.length);
    stream.write(payload);
    stream.flush();
  }
}
