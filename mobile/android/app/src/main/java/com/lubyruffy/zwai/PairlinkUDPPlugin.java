package com.lubyruffy.zwai;

import android.os.Handler;
import android.os.Looper;
import android.util.Base64;
import com.getcapacitor.JSArray;
import com.getcapacitor.JSObject;
import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.CapacitorPlugin;
import java.net.DatagramPacket;
import java.net.DatagramSocket;
import java.net.Inet4Address;
import java.net.InetAddress;
import java.net.NetworkInterface;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Enumeration;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicBoolean;

/** Datagram socket for pairlink LAN punch. The WebView has no raw UDP. */
@CapacitorPlugin(name = "PairlinkUDP")
public class PairlinkUDPPlugin extends Plugin {
  private final Handler main = new Handler(Looper.getMainLooper());
  private final ExecutorService workers = Executors.newCachedThreadPool();
  private final AtomicBoolean open = new AtomicBoolean(false);
  private DatagramSocket socket;
  private Thread reader;

  @PluginMethod
  public void open(PluginCall call) {
    workers.execute(() -> {
      try {
        closeLocked();
        DatagramSocket next = new DatagramSocket(0);
        next.setReuseAddress(true);
        socket = next;
        open.set(true);
        reader = new Thread(this::readLoop, "pairlink-udp");
        reader.setDaemon(true);
        reader.start();
        JSObject result = new JSObject();
        result.put("endpoints", endpoints(next.getLocalPort()));
        main.post(() -> call.resolve(result));
      } catch (Exception error) {
        main.post(() -> call.reject(error.getMessage() == null ? "udp_unavailable" : error.getMessage()));
      }
    });
  }

  @PluginMethod
  public void send(PluginCall call) {
    String to = call.getString("to", "");
    String data = call.getString("data", "");
    Endpoint endpoint = parse(to);
    if (endpoint == null || data.isEmpty()) {
      call.reject("bad_datagram");
      return;
    }
    workers.execute(() -> {
      try {
        DatagramSocket current = socket;
        if (current == null || current.isClosed()) {
          main.post(() -> call.reject("udp_closed"));
          return;
        }
        byte[] bytes = Base64.decode(data, Base64.DEFAULT);
        DatagramPacket packet = new DatagramPacket(bytes, bytes.length, endpoint.address, endpoint.port);
        current.send(packet);
        main.post(call::resolve);
      } catch (Exception error) {
        main.post(() -> call.reject(error.getMessage() == null ? "send_failed" : error.getMessage()));
      }
    });
  }

  @PluginMethod
  public void close(PluginCall call) {
    workers.execute(() -> {
      closeLocked();
      main.post(call::resolve);
    });
  }

  private void readLoop() {
    byte[] buffer = new byte[65535];
    while (open.get()) {
      DatagramSocket current = socket;
      if (current == null || current.isClosed()) return;
      try {
        DatagramPacket packet = new DatagramPacket(buffer, buffer.length);
        current.receive(packet);
        String from = packet.getAddress().getHostAddress() + ":" + packet.getPort();
        String data = Base64.encodeToString(packet.getData(), packet.getOffset(), packet.getLength(), Base64.NO_WRAP);
        JSObject event = new JSObject();
        event.put("from", from);
        event.put("data", data);
        main.post(() -> notifyListeners("datagram", event));
      } catch (Exception error) {
        if (!open.get()) return;
      }
    }
  }

  private void closeLocked() {
    open.set(false);
    DatagramSocket current = socket;
    socket = null;
    if (current != null) {
      try {
        current.close();
      } catch (Exception ignored) {
      }
    }
    Thread active = reader;
    reader = null;
    if (active != null) {
      try {
        active.join(500);
      } catch (InterruptedException ignored) {
        Thread.currentThread().interrupt();
      }
    }
  }

  private JSArray endpoints(int port) {
    JSArray out = new JSArray();
    out.put("127.0.0.1:" + port);
    for (String ip : ipv4Addresses()) {
      out.put(ip + ":" + port);
    }
    return out;
  }

  private static List<String> ipv4Addresses() {
    List<String> out = new ArrayList<>();
    try {
      Enumeration<NetworkInterface> interfaces = NetworkInterface.getNetworkInterfaces();
      if (interfaces == null) return out;
      for (NetworkInterface nif : Collections.list(interfaces)) {
        if (!nif.isUp() || nif.isLoopback()) continue;
        for (InetAddress address : Collections.list(nif.getInetAddresses())) {
          if (!(address instanceof Inet4Address) || address.isLoopbackAddress()) continue;
          out.add(address.getHostAddress());
        }
      }
    } catch (Exception ignored) {
    }
    return out;
  }

  private static Endpoint parse(String value) {
    if (value == null || value.isEmpty()) return null;
    int at = value.lastIndexOf(':');
    if (at <= 0 || at == value.length() - 1) return null;
    try {
      String host = value.substring(0, at).replace("[", "").replace("]", "");
      int port = Integer.parseInt(value.substring(at + 1));
      return new Endpoint(InetAddress.getByName(host), port);
    } catch (Exception error) {
      return null;
    }
  }

  private static final class Endpoint {
    final InetAddress address;
    final int port;

    Endpoint(InetAddress address, int port) {
      this.address = address;
      this.port = port;
    }
  }
}
