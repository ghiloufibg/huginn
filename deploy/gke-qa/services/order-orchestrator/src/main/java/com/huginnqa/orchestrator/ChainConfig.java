package com.huginnqa.orchestrator;

import java.io.IOException;
import java.util.UUID;

import jakarta.servlet.FilterChain;
import jakarta.servlet.ServletException;
import jakarta.servlet.http.HttpServletRequest;
import jakarta.servlet.http.HttpServletResponse;
import org.slf4j.MDC;
import org.springframework.boot.web.servlet.FilterRegistrationBean;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;
import org.springframework.core.Ordered;
import org.springframework.web.client.RestClient;
import org.springframework.web.filter.OncePerRequestFilter;
import org.zalando.logbook.Logbook;
import org.zalando.logbook.Sink;
import org.zalando.logbook.json.JsonHttpLogFormatter;
import org.zalando.logbook.logstash.LogstashLogbackSink;
import org.zalando.logbook.spring.LogbookClientHttpRequestInterceptor;

/**
 * Logging and calls of the M25 chain (docs/plan/M25-gke-full-qa.md §3.1): Logbook
 * writes each request and reply this service receives or sends as one JSON line;
 * the correlation id of the caller is in the MDC for every line of the request.
 */
@Configuration
public class ChainConfig {

    @Bean
    Sink logbookSink() {
        return new LogstashLogbackSink(new JsonHttpLogFormatter());
    }

    /** The RestClient of the Boot builder (tracing, timeouts) plus Logbook for the calls it makes. */
    @Bean
    RestClient restClient(RestClient.Builder builder, Logbook logbook) {
        return builder.requestInterceptor(new LogbookClientHttpRequestInterceptor(logbook)).build();
    }

    @Bean
    FilterRegistrationBean<OncePerRequestFilter> correlationFilter() {
        var f = new OncePerRequestFilter() {
            @Override
            protected void doFilterInternal(HttpServletRequest req, HttpServletResponse res, FilterChain chain)
                    throws ServletException, IOException {
                String id = req.getHeader(Chain.CORRELATION);
                if (id == null || id.isBlank()) {
                    id = UUID.randomUUID().toString();
                }
                MDC.put("correlationId", id);
                res.setHeader(Chain.CORRELATION, id);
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
