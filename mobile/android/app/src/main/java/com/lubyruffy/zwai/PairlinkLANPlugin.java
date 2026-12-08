package com.lubyruffy.zwai;

import android.content.Context;
import android.annotation.SuppressLint;
import android.net.ConnectivityManager;
import android.net.InetAddresses;
import android.net.LinkProperties;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.NetworkRequest;
import android.net.RouteInfo;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.util.Base64;
import androidx.annotation.RequiresApi;
import com.getcapacitor.JSObject;
import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.CapacitorPlugin;
import java.io.BufferedInputStream;
import java.io.BufferedOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.Socket;
import java.security.GeneralSecurityException;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.security.cert.CertificateEncodingException;
import java.security.cert.CertificateException;
import java.security.cert.X509Certificate;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.Map;
import java.util.Objects;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.ScheduledFuture;
import java.util.concurrent.Semaphore;
import java.util.concurrent.TimeUnit;
import javax.net.ssl.SSLContext;
import javax.net.ssl.SSLSocket;
import javax.net.ssl.TrustManager;
import javax.net.ssl.X509TrustManager;

/** A pinned, Wi-Fi-only framed stream. Pairlink owns admission and the RPCs. */
@CapacitorPlugin(name = "PairlinkLAN")
public final class PairlinkLANPlugin extends Plugin {
  private static final int OPEN_TIMEOUT_MS = 800;
  private static final int WRITE_TIMEOUT_MS = 1500;
  private static final int MAX_CONNECTIONS = 32;
  private static final int MAX_WRITES = 8;
  private static final int MAX_READ_EVENTS = 8;

  private final Handler main = new Handler(Looper.getMainLooper());
  private final ExecutorService workers = Executors.newCachedThreadPool();
  private final ScheduledExecutorService deadlines = Executors.newSingleThreadScheduledExecutor();
  // This monitor guards admission, the pending calls, and the socket owner.
  // Blocking I/O runs only on the workers.
  private final Map<String, Session> sessions = new HashMap<>();
  private volatile boolean destroyed;

  private static final class Session {
    final String id;
    final Semaphore readEvents = new Semaphore(MAX_READ_EVENTS);
    final ArrayDeque<Write> writes = new ArrayDeque<>();
    PluginCall opening;
    Socket rawSocket;
    Socket socket;
    DataOutputStream output;
    ConnectivityManager connectivity;
    ConnectivityManager.NetworkCallback networkObserver;
    boolean ready;
    volatile boolean discardEvents;

    Session(String id, PluginCall call) {
      this.id = id;
      this.opening = call;
    }
  }

  private static final class Write {
    final PluginCall call;
    final byte[] payload;

    Write(PluginCall call, byte[] payload) {
      this.call = call;
      this.payload = payload;
    }
  }

  @PluginMethod
  public void supported(PluginCall call) {
    JSObject result = new JSObject();
    result.put("supported", Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q);
    call.resolve(result);
  }

  @PluginMethod
  public void open(PluginCall call) {
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
      call.reject("lan_tls_unavailable");
      return;
    }
    String id = call.getString("id", "");
    String host = call.getString("host", "");
    int port = call.getInt("port", 0);
    byte[] pin = decodePin(call.getString("pin", ""));
    InetAddress address = localAddress(host);
    if (id.isEmpty() || id.length() > 128 || address == null || port < 1 || port > 65535 || pin == null) {
      call.reject("lan_endpoint_invalid");
      return;
    }
    synchronized (this) {
      if (destroyed || sessions.containsKey(id) || sessions.size() >= MAX_CONNECTIONS) {
        call.reject("lan_unavailable");
        return;
      }
      Session session = new Session(id, call);
      sessions.put(id, session);
      ScheduledFuture<?> deadline = deadlines.schedule(() -> expireOpen(session), OPEN_TIMEOUT_MS, TimeUnit.MILLISECONDS);
      workers.execute(() -> connect(session, address, port, pin, deadline));
    }
  }

  @RequiresApi(Build.VERSION_CODES.Q)
  private void connect(Session session, InetAddress address, int port, byte[] pin, ScheduledFuture<?> deadline) {
    try {
      ConnectivityManager connectivity = (ConnectivityManager) getContext().getSystemService(Context.CONNECTIVITY_SERVICE);
      Network wifi = onLinkWiFi(connectivity, address);
      if (wifi == null) throw new IOException("lan_not_on_link");
      if (!watchNetwork(session, connectivity, wifi, address)) return;
      Socket raw = wifi.getSocketFactory().createSocket();
      if (!adopt(session, raw, true)) return;
      raw.setTcpNoDelay(true);
      raw.connect(new InetSocketAddress(address, port), OPEN_TIMEOUT_MS);
      SSLContext tls = SSLContext.getInstance("TLSv1.3");
      tls.init(null, new TrustManager[] { new PinnedLeaf(pin) }, null);
      SSLSocket socket = (SSLSocket) tls.getSocketFactory().createSocket(raw, address.getHostAddress(), port, true);
      if (!adopt(session, socket, false)) return;
      socket.setEnabledProtocols(new String[] { "TLSv1.3" });
      socket.setSoTimeout(OPEN_TIMEOUT_MS);
      socket.startHandshake();
      socket.setSoTimeout(0);
      DataInputStream input = new DataInputStream(new BufferedInputStream(socket.getInputStream()));
      DataOutputStream output = new DataOutputStream(new BufferedOutputStream(socket.getOutputStream()));
      synchronized (this) {
        if (sessions.get(session.id) != session) return;
        session.output = output;
        session.ready = true;
        PluginCall opening = session.opening;
        session.opening = null;
        main.post(opening::resolve);
      }
      deadline.cancel(false);
      read(session, input);
    } catch (IOException | GeneralSecurityException | RuntimeException error) {
      finish(session, "lan_disconnected", true);
    } finally {
      deadline.cancel(false);
    }
  }

  @RequiresApi(Build.VERSION_CODES.Q)
  private boolean watchNetwork(Session session, ConnectivityManager connectivity, Network wifi, InetAddress address) {
    NetworkRequest request = new NetworkRequest.Builder()
        .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
        .addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
        .build();
    ConnectivityManager.NetworkCallback observer = new ConnectivityManager.NetworkCallback() {
      @Override
      public void onLost(Network network) {
        if (wifi.equals(network)) finish(session, "lan_not_on_link", true);
      }

      @Override
      public void onLinkPropertiesChanged(Network network, LinkProperties properties) {
        if (wifi.equals(network) && !onLink(properties, address)) finish(session, "lan_not_on_link", true);
      }
    };
    synchronized (this) {
      if (sessions.get(session.id) != session) return false;
      connectivity.registerNetworkCallback(request, observer);
      session.connectivity = connectivity;
      session.networkObserver = observer;
    }
    if (onLink(connectivity.getLinkProperties(wifi), address)) return true;
    finish(session, "lan_not_on_link", true);
    return false;
  }

  private boolean adopt(Session session, Socket socket, boolean raw) {
    synchronized (this) {
      if (sessions.get(session.id) == session) {
        if (raw) session.rawSocket = socket;
        session.socket = socket;
        return true;
      }
    }
    closeSocket(socket);
    return false;
  }

  private void read(Session session, DataInputStream input) {
    try {
      for (;;) {
        byte[] bytes = PairlinkLANFrame.read(input);
        session.readEvents.acquire();
        String base64 = Base64.encodeToString(bytes, Base64.NO_WRAP);
        synchronized (this) {
          if (sessions.get(session.id) != session) return;
          main.post(() -> {
            try {
              if (!destroyed && !session.discardEvents) {
                JSObject event = new JSObject();
                event.put("id", session.id);
                event.put("data", base64);
                notifyListeners("frame", event);
              }
            } finally {
              session.readEvents.release();
            }
          });
        }
      }
    } catch (InterruptedException error) {
      Thread.currentThread().interrupt();
    } catch (IOException error) {
      // EOF closes this transport and lets Pairlink choose the next path.
    } finally {
      finish(session, "lan_disconnected", true);
    }
  }

  @PluginMethod
  public void send(PluginCall call) {
    String id = call.getString("id", "");
    String data = call.getString("data", "");
    byte[] payload;
    try {
      if (data.length() > PairlinkLANFrame.MAX_ENCODED_SIZE) throw new IllegalArgumentException();
      payload = Base64.decode(data, Base64.NO_WRAP);
      if (!PairlinkLANFrame.validSize(payload.length)) throw new IllegalArgumentException();
    } catch (IllegalArgumentException error) {
      call.reject("lan_frame_invalid");
      return;
    }
    Session session;
    synchronized (this) {
      session = sessions.get(id);
      if (session == null || !session.ready) {
        call.reject("lan_disconnected");
        return;
      }
      if (session.writes.size() < MAX_WRITES) {
        session.writes.add(new Write(call, payload));
        if (session.writes.size() == 1) workers.execute(() -> write(session));
        return;
      }
    }
    call.reject("lan_write_overflow");
    finish(session, "lan_write_overflow", true);
  }

  private void write(Session session) {
    for (;;) {
      Write next;
      ScheduledFuture<?> deadline;
      synchronized (this) {
        if (sessions.get(session.id) != session || session.writes.isEmpty()) return;
        next = session.writes.getFirst();
        deadline = deadlines.schedule(() -> expireWrite(session, next), WRITE_TIMEOUT_MS, TimeUnit.MILLISECONDS);
      }
      try {
        PairlinkLANFrame.write(session.output, next.payload);
      } catch (IOException error) {
        finish(session, "lan_disconnected", true);
        return;
      } finally {
        deadline.cancel(false);
      }
      synchronized (this) {
        if (sessions.get(session.id) != session) return;
        session.writes.removeFirst();
        main.post(next.call::resolve);
        if (session.writes.isEmpty()) return;
      }
    }
  }

  @PluginMethod
  public void close(PluginCall call) {
    Session session;
    synchronized (this) {
      session = sessions.get(call.getString("id", ""));
      if (session != null) session.discardEvents = true;
    }
    if (session != null) finish(session, "lan_closed", false);
    call.resolve();
  }

  @Override
  protected void handleOnDestroy() {
    ArrayList<Session> closing;
    synchronized (this) {
      destroyed = true;
      closing = new ArrayList<>(sessions.values());
    }
    for (Session session : closing) finish(session, "lan_closed", false);
    deadlines.shutdownNow();
    workers.shutdownNow();
  }

  private void expireOpen(Session session) {
    finish(session, "lan_connect_timeout", true, null, true);
  }

  private void expireWrite(Session session, Write writing) {
    finish(session, "lan_write_timeout", true, writing, false);
  }

  private void finish(Session session, String reason, boolean notify) {
    finish(session, reason, notify, null, false);
  }

  private void finish(Session session, String reason, boolean notify, Write writing, boolean openingOnly) {
    synchronized (this) {
      if (sessions.get(session.id) != session || (openingOnly && session.ready)
          || (writing != null && session.writes.peekFirst() != writing)) return;
      sessions.remove(session.id);
      if (session.opening != null) {
        PluginCall pending = session.opening;
        session.opening = null;
        main.post(() -> pending.reject(reason));
      }
      for (Write write : session.writes) main.post(() -> write.call.reject(reason));
      session.writes.clear();
      if (notify && session.ready) main.post(() -> {
        if (!destroyed && !session.discardEvents) {
          JSObject event = new JSObject();
          event.put("id", session.id);
          notifyListeners("closed", event);
        }
      });
    }
    // Closing the bound socket first interrupts a blocked TLS read or write.
    closeSocket(session.rawSocket);
    if (session.socket != session.rawSocket) closeSocket(session.socket);
    if (session.networkObserver != null) {
      session.connectivity.unregisterNetworkCallback(session.networkObserver);
    }
  }

  private static void closeSocket(Socket socket) {
    if (socket == null) return;
    try {
      socket.close();
    } catch (IOException ignored) {
      // Ownership is already removed. No later callback can use this socket.
    }
  }

  @RequiresApi(Build.VERSION_CODES.Q)
  private static InetAddress localAddress(String host) {
    if (host.isEmpty() || host.contains("%")) return null;
    byte[] address;
    InetAddress parsed;
    try {
      parsed = InetAddresses.parseNumericAddress(host);
      address = parsed.getAddress();
    } catch (IllegalArgumentException error) {
      return null;
    }
    int first = Byte.toUnsignedInt(address[0]);
    int second = Byte.toUnsignedInt(address[1]);
    if (address.length == 16) return (first & 0xfe) == 0xfc ? parsed : null;
    boolean privateV4 = first == 10 || first == 172 && second >= 16 && second <= 31
        || first == 192 && second == 168 || first == 169 && second == 254;
    return privateV4 ? parsed : null;
  }

  @RequiresApi(Build.VERSION_CODES.Q)
  private static Network onLinkWiFi(ConnectivityManager connectivity, InetAddress address) {
    if (connectivity == null) return null;
    for (Network candidate : connectivity.getAllNetworks()) {
      NetworkCapabilities capabilities = connectivity.getNetworkCapabilities(candidate);
      LinkProperties properties = connectivity.getLinkProperties(candidate);
      if (capabilities == null || !capabilities.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)
          || capabilities.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) continue;
      if (onLink(properties, address)) return candidate;
    }
    return null;
  }

  @RequiresApi(Build.VERSION_CODES.Q)
  private static boolean onLink(LinkProperties properties, InetAddress address) {
    if (properties == null) return false;
    // Inspect the actual connected route. Constructing IpPrefix is only public
    // from API 33, but stock TLS 1.3 sockets can connect from API 29.
    RouteInfo selected = null;
    for (RouteInfo route : properties.getRoutes()) {
      if (route.matches(address) && (selected == null || route.getDestination().getPrefixLength() > selected.getDestination().getPrefixLength())) {
        selected = route;
      }
    }
    return selected != null && !selected.isDefaultRoute() && !selected.hasGateway()
        && Objects.equals(selected.getInterface(), properties.getInterfaceName())
        && (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU || selected.getType() == RouteInfo.RTN_UNICAST);
  }

  private static byte[] decodePin(String pin) {
    if (!pin.matches("[0-9a-f]{64}")) return null;
    byte[] bytes = new byte[32];
    for (int i = 0; i < bytes.length; i++) bytes[i] = (byte) Integer.parseInt(pin.substring(i * 2, i * 2 + 2), 16);
    return bytes;
  }

  // Pairlink gives us one exact ephemeral leaf digest over its authenticated
  // relay session. System trust roots would widen that authority.
  @SuppressLint("CustomX509TrustManager")
  static final class PinnedLeaf implements X509TrustManager {
    private final byte[] pin;

    PinnedLeaf(byte[] pin) {
      this.pin = pin.clone();
    }

    @Override
    public X509Certificate[] getAcceptedIssuers() {
      return new X509Certificate[0];
    }

    @Override
    public void checkClientTrusted(X509Certificate[] chain, String authentication) throws CertificateException {
      throw new CertificateException("lan_client_certificate_unexpected");
    }

    @Override
    public void checkServerTrusted(X509Certificate[] chain, String authentication) throws CertificateException {
      if (chain == null || chain.length == 0) throw new CertificateException("lan_peer_certificate_missing");
      try {
        byte[] actual = MessageDigest.getInstance("SHA-256").digest(chain[0].getEncoded());
        if (!MessageDigest.isEqual(pin, actual)) throw new CertificateException("lan_peer_mismatch");
      } catch (CertificateEncodingException | NoSuchAlgorithmException error) {
        throw new CertificateException("lan_peer_certificate_invalid", error);
      }
    }
  }
}
