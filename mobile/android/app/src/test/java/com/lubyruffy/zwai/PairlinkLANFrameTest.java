package com.lubyruffy.zwai;

import static org.junit.Assert.assertArrayEquals;
import static org.junit.Assert.assertThrows;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.EOFException;
import java.io.IOException;
import java.util.Random;
import org.junit.Test;

public class PairlinkLANFrameTest {
  @Test
  public void contiguousSmallAndLargeFramesKeepTheirExactBytesAcrossPartialReads() throws IOException {
    byte[][] messages = new byte[][] {new byte[1], new byte[13_000], new byte[18_000], new byte[PairlinkLANFrame.MAX_SIZE]};
    ByteArrayOutputStream bytes = new ByteArrayOutputStream();
    DataOutputStream output = new DataOutputStream(bytes);
    Random random = new Random(42);
    for (byte[] message : messages) {
      random.nextBytes(message);
      PairlinkLANFrame.write(output, message);
    }
    DataInputStream input = new DataInputStream(new ByteArrayInputStream(bytes.toByteArray()) {
      @Override
      public synchronized int read(byte[] buffer, int offset, int length) {
        return super.read(buffer, offset, Math.min(length, 17));
      }
    });
    for (byte[] message : messages) assertArrayEquals(message, PairlinkLANFrame.read(input));
    assertThrows(EOFException.class, () -> PairlinkLANFrame.read(input));
  }

  @Test
  public void malformedLengthAndTruncatedBodyCannotReachPairlink() throws IOException {
    assertThrows(EOFException.class, () -> PairlinkLANFrame.read(input(new byte[] {0, 0, 1})));
    assertThrows(EOFException.class, () -> PairlinkLANFrame.read(input(new byte[] {0, 0, 0, 2, 1})));
    for (int invalid : new int[] {0, -1, PairlinkLANFrame.MAX_SIZE + 1, Integer.MAX_VALUE}) {
      ByteArrayOutputStream bytes = new ByteArrayOutputStream();
      new DataOutputStream(bytes).writeInt(invalid);
      assertThrows(IOException.class, () -> PairlinkLANFrame.read(input(bytes.toByteArray())));
    }
    DataOutputStream output = new DataOutputStream(new ByteArrayOutputStream());
    assertThrows(IOException.class, () -> PairlinkLANFrame.write(output, new byte[0]));
    assertThrows(IOException.class, () -> PairlinkLANFrame.write(output, new byte[PairlinkLANFrame.MAX_SIZE + 1]));
  }

  private static DataInputStream input(byte[] frame) {
    return new DataInputStream(new ByteArrayInputStream(frame));
  }
}
