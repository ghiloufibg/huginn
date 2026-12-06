package com.huginnqa.payment;

import java.math.BigDecimal;
import java.util.Map;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.slf4j.MDC;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.client.ResourceAccessException;
import org.springframework.web.client.RestClient;
import org.springframework.web.client.RestClientResponseException;

/**
 * POST /payments: the middle of the M25 chain (docs/plan/M25-gke-full-qa.md §3.1).
 * It stores the payment, writes the ledger entry, and answers. X-Fail:
 * {@code payment502} answers 502 after the SQL; {@code ledger-silent} and
 * {@code retry} are passed on to the ledger. On a 5xx the ledger is called
 * ONCE more with the same correlation id, so its service receives the trace twice (H-5).
 */
@RestController
public class ChargeController {

    private static final Logger log = LoggerFactory.getLogger(ChargeController.class);

    private final PaymentRepository payments;
    private final RestClient http;
    private final ObjectMapper json;
    private final String ledgerUrl;

    ChargeController(PaymentRepository payments, RestClient http, ObjectMapper json,
            @Value("${chain.ledger-url:http://ledger-stub:8080}") String ledgerUrl) {
        this.payments = payments;
        this.http = http;
        this.json = json;
        this.ledgerUrl = ledgerUrl;
    }

    @PostMapping("/payments")
    public ResponseEntity<Map<String, Object>> charge(
            @RequestHeader(value = Chain.FAIL, required = false) String fail,
            @RequestBody(required = false) byte[] body) {
        long orderRef = 0;
        BigDecimal amount = BigDecimal.ZERO;
        try {
            JsonNode n = json.readTree(body == null ? new byte[0] : body);
            orderRef = n.path("orderId").asLong();
            amount = n.path("amount").decimalValue();
        } catch (Exception e) {
            // a body that is not valid JSON (invalid UTF-8, J-4): the payment is still taken
            log.warn("payment body is not valid JSON: {}", e.getMessage());
        }
        var payment = new PaymentEntity(orderRef, amount);
        payment.events.add(new PaymentEntity.Event(payment, "RECEIVED"));
        payments.save(payment);
        payments.withEvents(orderRef);
        long above = payments.aboveAverage();
        log.info("payment {} for order {} stored: {} payments above the average", payment.id(), orderRef, above);

        if ("payment502".equals(fail)) {
            payments.setStatus(payment.id(), "FAILED");
            log.error("payment {} refused by the acquirer: bad gateway", payment.id());
            return ResponseEntity.status(HttpStatus.BAD_GATEWAY).body(Map.of("payment", payment.id(), "status", "FAILED"));
        }
        try {
            callLedger(fail, payment.id());
            payments.setStatus(payment.id(), "SETTLED");
            return ResponseEntity.ok(Map.of("payment", payment.id(), "status", "SETTLED"));
        } catch (ResourceAccessException e) {
            payments.setStatus(payment.id(), "UNKNOWN");
            log.error("payment {}: the ledger did not answer in time", payment.id(), e);
            return ResponseEntity.status(HttpStatus.GATEWAY_TIMEOUT).body(Map.of("payment", payment.id(), "status", "UNKNOWN"));
        } catch (RestClientResponseException e) {
            payments.setStatus(payment.id(), "FAILED");
            log.error("payment {}: the ledger answered {}", payment.id(), e.getStatusCode().value());
            return ResponseEntity.status(HttpStatus.BAD_GATEWAY).body(Map.of("payment", payment.id(), "status", "FAILED"));
        }
    }

    private void callLedger(String fail, Long paymentId) {
        try {
            postEntry(fail, paymentId);
        } catch (RestClientResponseException e) {
            if (!e.getStatusCode().is5xxServerError()) {
                throw e;
            }
            log.warn("payment {}: the ledger answered {}, trying once more", paymentId, e.getStatusCode().value());
            postEntry(fail, paymentId); // the same correlation id: the ledger's service sees the trace twice
        }
    }

    private void postEntry(String fail, Long paymentId) {
        http.post().uri(ledgerUrl + "/entries")
                .contentType(MediaType.APPLICATION_JSON)
                .headers(h -> {
                    h.set(Chain.CORRELATION, MDC.get("correlationId"));
                    if (fail != null) {
                        h.set(Chain.FAIL, fail);
                    }
                })
                .body("{\"payment\":" + paymentId + ",\"kind\":\"debit\"}")
                .retrieve().toBodilessEntity();
    }
}
