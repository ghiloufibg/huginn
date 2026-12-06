package com.huginnqa.orchestrator;

import static net.logstash.logback.argument.StructuredArguments.kv;

import java.math.BigDecimal;
import java.nio.charset.StandardCharsets;
import java.util.Map;
import java.util.concurrent.ThreadLocalRandom;

import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.slf4j.MDC;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.client.ResourceAccessException;
import org.springframework.web.client.RestClient;
import org.springframework.web.client.RestClientResponseException;

/**
 * POST /orders: the entry of the M25 chain (docs/plan/M25-gke-full-qa.md §3.1).
 * It writes the order to H2, calls the payment service, and answers. The loadgen
 * asks for one failure at a time with the X-Fail header:
 * <ul>
 *   <li>{@code payment502}, {@code ledger-silent}, {@code retry}: passed on to the next services;</li>
 *   <li>{@code nocorr}: a call logged as an exchange line without a correlation key (H-6);</li>
 *   <li>{@code badbody}: a body with invalid UTF-8 and an ANSI sequence (J-4);</li>
 *   <li>{@code bigbody}: a body of 300 KB (J-5);</li>
 *   <li>{@code exception}: an exception with a stack trace inside the request.</li>
 * </ul>
 */
@RestController
public class OrderController {

    private static final Logger log = LoggerFactory.getLogger(OrderController.class);
    private static final String[] SKUS = {"sku-anvil", "sku-rope", "sku-lantern", "sku-boots"};

    private final OrderRepository orders;
    private final RestClient http;
    private final OrderPublisher publisher;
    private final String paymentUrl;

    OrderController(OrderRepository orders, RestClient http, OrderPublisher publisher,
            @Value("${chain.payment-url:http://payment-service:8080}") String paymentUrl) {
        this.orders = orders;
        this.http = http;
        this.publisher = publisher;
        this.paymentUrl = paymentUrl;
    }

    @PostMapping("/orders")
    public ResponseEntity<Map<String, Object>> place(@RequestHeader(value = Chain.FAIL, required = false) String fail) {
        var rnd = ThreadLocalRandom.current();
        var order = new OrderEntity("customer-" + rnd.nextInt(1000), BigDecimal.valueOf(rnd.nextInt(10, 5000), 2));
        order.lines.add(new OrderEntity.Line(order, SKUS[rnd.nextInt(SKUS.length)], rnd.nextInt(1, 6)));
        order.lines.add(new OrderEntity.Line(order, SKUS[rnd.nextInt(SKUS.length)], rnd.nextInt(1, 6)));
        orders.save(order);
        orders.withLines(order.id());
        int above = orders.aboveAverage().size();
        BigDecimal recent = orders.recentTotal();
        log.info("order {} stored: {} orders above the average, {} in the last five", order.id(), above, recent);

        try {
            if ("exception".equals(fail)) {
                reserveStock(order.id());
            }
            if ("nocorr".equals(fail)) {
                // A request line shaped like an exchange but with no correlation key: the request tree
                // must leave it alone, never pair it by time or order (H-6).
                log.info("Outgoing Request: GET /untracked/{}", order.id(),
                        kv("http", Map.of("type", "request", "origin", "local", "method", "GET",
                                "uri", "http://audit-stream/untracked/" + order.id())));
            }
            ResponseEntity<String> paid = http.post().uri(paymentUrl + "/payments")
                    .contentType(MediaType.APPLICATION_JSON)
                    .headers(h -> {
                        h.set(Chain.CORRELATION, MDC.get("correlationId"));
                        if (fail != null) {
                            h.set(Chain.FAIL, fail);
                        }
                    })
                    .body(paymentBody(order, fail))
                    .retrieve().toEntity(String.class);
            orders.setStatus(order.id(), "CONFIRMED");
            publisher.publish(order.id(), "{\"orderId\":" + order.id() + ",\"status\":\"CONFIRMED\"}");
            return ResponseEntity.ok(Map.of("order", order.id(), "status", "CONFIRMED", "payment", paid.getStatusCode().value()));
        } catch (RestClientResponseException e) {
            orders.setStatus(order.id(), "FAILED");
            log.error("order {} failed: payment answered {}", order.id(), e.getStatusCode().value());
            return ResponseEntity.status(HttpStatus.BAD_GATEWAY).body(Map.of("order", order.id(), "status", "FAILED"));
        } catch (ResourceAccessException e) {
            orders.setStatus(order.id(), "TIMEOUT");
            log.error("order {} failed: payment did not answer in time", order.id(), e);
            return ResponseEntity.status(HttpStatus.GATEWAY_TIMEOUT).body(Map.of("order", order.id(), "status", "TIMEOUT"));
        } catch (IllegalStateException e) {
            orders.setStatus(order.id(), "FAILED");
            log.error("order {} failed while reserving stock", order.id(), e);
            return ResponseEntity.status(HttpStatus.INTERNAL_SERVER_ERROR).body(Map.of("order", order.id(), "status", "FAILED"));
        }
    }

    /** The JSON the payment service gets: readable, or a failure of the body (J-4, J-5). */
    private byte[] paymentBody(OrderEntity order, String fail) {
        String json = "{\"orderId\":" + order.id() + ",\"amount\":" + order.amount() + ",\"currency\":\"EUR\","
                + "\"card\":{\"brand\":\"visa\",\"last4\":\"4242\"},\"items\":[" + "{\"sku\":\"sku-anvil\",\"qty\":1}]";
        if ("bigbody".equals(fail)) {
            return (json + ",\"note\":\"" + "x".repeat(300 * 1024) + "\"}").getBytes(StandardCharsets.UTF_8);
        }
        if ("badbody".equals(fail)) {
            // invalid UTF-8 (0xFF 0xFE) and an ANSI colour sequence inside a string value
            byte[] head = (json + ",\"note\":\"bad ").getBytes(StandardCharsets.UTF_8);
            byte[] bad = {(byte) 0xFF, (byte) 0xFE, 0x1B, '[', '3', '1', 'm', 'r', 'e', 'd', 0x1B, '[', '0', 'm'};
            byte[] tail = "\"}".getBytes(StandardCharsets.UTF_8);
            byte[] out = new byte[head.length + bad.length + tail.length];
            System.arraycopy(head, 0, out, 0, head.length);
            System.arraycopy(bad, 0, out, head.length, bad.length);
            System.arraycopy(tail, 0, out, head.length + bad.length, tail.length);
            return out;
        }
        return (json + "}").getBytes(StandardCharsets.UTF_8);
    }

    /** Three frames deep, so the stack trace has the application's frames and the framework's. */
    private void reserveStock(Long orderId) {
        checkWarehouse(orderId);
    }

    private void checkWarehouse(Long orderId) {
        throw new IllegalStateException("warehouse eu-west answered 'no stock' for order " + orderId);
    }
}
