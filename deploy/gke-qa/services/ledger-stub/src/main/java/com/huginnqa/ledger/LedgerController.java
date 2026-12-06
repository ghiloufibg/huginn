package com.huginnqa.ledger;

import java.util.Map;
import java.util.Set;
import java.util.UUID;
import java.util.concurrent.ConcurrentHashMap;

import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.slf4j.MDC;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RestController;

/**
 * POST /entries. The loadgen asks for a failure with the X-Fail header, which the
 * orchestrator and the payment service pass on (docs/plan/M25 §3.1):
 * <ul>
 *   <li>{@code ledger-silent}: never answers, so the caller times out and the
 *       request line has no reply line (H-4).</li>
 *   <li>{@code retry}: the first call of a correlation id gets a 500, the second
 *       is accepted: the same trace reaches this service twice (H-5).</li>
 * </ul>
 */
@RestController
public class LedgerController {

    private static final Logger log = LoggerFactory.getLogger(LedgerController.class);
    private final Set<String> failedOnce = ConcurrentHashMap.newKeySet();

    @PostMapping("/entries")
    public ResponseEntity<Map<String, Object>> entry(
            @RequestHeader(value = "X-Fail", required = false) String fail,
            @RequestBody(required = false) String body) throws InterruptedException {
        String correlationId = MDC.get("correlationId");
        if ("ledger-silent".equals(fail)) {
            log.warn("ledger entry for {} is stuck: no answer will be written", correlationId);
            Thread.sleep(10 * 60 * 1000L); // the caller gave up long before
        }
        if ("retry".equals(fail) && failedOnce.add(correlationId)) {
            log.error("ledger could not write the entry for {}: storage busy", correlationId);
            return ResponseEntity.status(HttpStatus.INTERNAL_SERVER_ERROR).body(Map.of("error", "storage busy"));
        }
        String entry = UUID.randomUUID().toString();
        log.info("ledger entry {} written for {}", entry, correlationId);
        return ResponseEntity.ok(Map.of("entry", entry, "status", "written"));
    }
}
