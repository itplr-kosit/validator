package org.kosit.validator.testdata;

import java.io.IOException;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.atomic.AtomicInteger;

import com.sun.net.httpserver.HttpServer;

/**
 * A local HTTP server for tests that must prove that something is <b>not</b> fetched: it serves the same small XML
 * document for every path and counts the requests it receives. It is bound to {@code 127.0.0.1} on a random port.
 *
 * <pre>
 * try (CountingHttpServer server = CountingHttpServer.start("&lt;s&gt;OUTSIDE&lt;/s&gt;")) {
 *     ... reference server.uri("remote.xml") ...
 *     assertThat(server.getRequestCount()).isZero();
 * }
 * </pre>
 *
 * @author Andreas Schmitz
 */
public final class CountingHttpServer implements AutoCloseable {

    private final HttpServer server;

    private final AtomicInteger requests = new AtomicInteger();

    private CountingHttpServer(final String content) throws IOException {
        final byte[] body = content.getBytes(StandardCharsets.UTF_8);
        this.server = HttpServer.create(new InetSocketAddress(InetAddress.getByName("127.0.0.1"), 0), 0);
        this.server.createContext("/", exchange -> {
            this.requests.incrementAndGet();
            exchange.getResponseHeaders().add("Content-Type", "application/xml");
            exchange.sendResponseHeaders(200, body.length);
            try ( final OutputStream out = exchange.getResponseBody() ) {
                out.write(body);
            }
        });
        this.server.start();
    }

    /**
     * Starts a server.
     *
     * @param content the document served for every path
     * @return the running server, never {@code null}
     * @throws IOException if the server can not be started
     */
    public static CountingHttpServer start(final String content) throws IOException {
        return new CountingHttpServer(content);
    }

    /**
     * @param path the path below the root of the server, e.g. {@code remote.xml}
     * @return the {@code http:} URI of the path on this server, never {@code null}
     */
    public URI uri(final String path) {
        return URI.create("http://127.0.0.1:" + this.server.getAddress().getPort() + "/" + path);
    }

    /**
     * @return the number of requests received so far
     */
    public int getRequestCount() {
        return this.requests.get();
    }

    @Override
    public void close() {
        this.server.stop(0);
    }
}
