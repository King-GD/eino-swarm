package com.lubyruffy.zwai;

import static org.junit.Assert.assertThrows;

import java.security.KeyStore;
import java.security.MessageDigest;
import java.security.cert.CertificateException;
import java.security.cert.X509Certificate;
import javax.net.ssl.TrustManagerFactory;
import javax.net.ssl.X509TrustManager;
import org.junit.Test;

public class PairlinkLANPinTest {
  @Test
  public void aTrustedChainStillRequiresTheExactPairedLeaf() throws Exception {
    TrustManagerFactory factory = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm());
    factory.init((KeyStore) null);
    X509Certificate[] certificates = ((X509TrustManager) factory.getTrustManagers()[0]).getAcceptedIssuers();
    X509Certificate expected = certificates[0];
    X509Certificate different = certificates[1];
    byte[] pin = MessageDigest.getInstance("SHA-256").digest(expected.getEncoded());
    PairlinkLANPlugin.PinnedLeaf trust = new PairlinkLANPlugin.PinnedLeaf(pin);

    trust.checkServerTrusted(new X509Certificate[] {expected}, "EC");
    assertThrows(CertificateException.class,
        () -> trust.checkServerTrusted(new X509Certificate[] {different, expected}, "EC"));
    assertThrows(CertificateException.class, () -> trust.checkServerTrusted(new X509Certificate[0], "EC"));
    assertThrows(CertificateException.class,
        () -> trust.checkClientTrusted(new X509Certificate[] {expected}, "EC"));
  }
}
