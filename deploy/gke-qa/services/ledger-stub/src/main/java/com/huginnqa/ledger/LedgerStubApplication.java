package com.huginnqa.ledger;

import java.io.IOException;
import java.util.UUID;

import jakarta.servlet.FilterChain;
import jakarta.servlet.ServletException;
import jakarta.servlet.http.HttpServletRequest;
import jakarta.servlet.http.HttpServletResponse;
import org.slf4j.MDC;
import org.springframework.boot.SpringApplication;
import org.springframework.boot.autoconfigure.SpringBootApplication;
import org.springframework.context.annotation.Bean;
import org.springframework.core.Ordered;
import org.springframework.boot.web.servlet.FilterRegistrationBean;
import org.springframework.web.filter.OncePerRequestFilter;
import org.zalando.logbook.Sink;
import org.zalando.logbook.json.JsonHttpLogFormatter;
import org.zalando.logbook.logstash.LogstashLogbackSink;

/**
 * Last service of the M25 HTTP chain. Logbook writes each request and reply as
 * one JSON line whose structured "http" field the exchanges rules of the format
 * read (docs/plan/M25-gke-full-qa.md §3.1).
 */
@SpringBootApplication
public class LedgerStubApplication {

    public static void main(String[] args) {
        SpringApplication.run(LedgerStubApplication.class, args);
    }

    /** Logbook's lines as structured fields of the JSON log, not as text. */
    @Bean
    Sink logbookSink() {
        return new LogstashLogbackSink(new JsonHttpLogFormatter());
    }

    /** The correlation id of the caller goes to the MDC, so every line of the request carries it. */
    @Bean
    FilterRegistrationBean<OncePerRequestFilter> correlationFilter() {
        var f = new OncePerRequestFilter() {
            @Override
            protected void doFilterInternal(HttpServletRequest req, HttpServletResponse res, FilterChain chain)
                    throws ServletException, IOException {
                String id = req.getHeader("X-Correlation-ID");
                if (id == null || id.isBlank()) {
                    id = UUID.randomUUID().toString();
                }
                MDC.put("correlationId", id);
                res.setHeader("X-Correlation-ID", id);
                try {
                    chain.doFilter(req, res);
                } finally {
                    MDC.remove("correlationId");
                }
            }
        };
        var reg = new FilterRegistrationBean<OncePerRequestFilter>(f);
        reg.setOrder(Ordered.HIGHEST_PRECEDENCE);
        return reg;
    }
}
