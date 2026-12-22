package com.uniworkos.samples;

import jakarta.servlet.http.HttpServletRequest;
import java.security.Principal;
import java.util.Arrays;
import java.util.List;
import java.util.Map;
import org.springframework.http.HttpHeaders;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.http.ResponseEntity;
import org.springframework.security.oauth2.server.authorization.OAuth2Authorization;
import org.springframework.security.oauth2.server.authorization.OAuth2AuthorizationService;
import org.springframework.security.oauth2.server.authorization.OAuth2TokenType;
import org.springframework.security.oauth2.server.authorization.client.RegisteredClient;
import org.springframework.security.oauth2.server.authorization.client.RegisteredClientRepository;
import org.springframework.security.web.csrf.CsrfToken;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.util.HtmlUtils;

@RestController
public class WebControllers {

    private final DemoStore store;
    private final OAuth2AuthorizationService authorizationService;
    private final RegisteredClientRepository clientRepository;
    private final SecurityConfig securityConfig;

    public WebControllers(
        DemoStore store,
        OAuth2AuthorizationService authorizationService,
        RegisteredClientRepository clientRepository,
        SecurityConfig securityConfig
    ) {
        this.store = store;
        this.authorizationService = authorizationService;
        this.clientRepository = clientRepository;
        this.securityConfig = securityConfig;
    }

    @GetMapping("/health")
    public Map<String, String> health() {
        return Map.of("status", "ok", "service", "auth-sample-java-spring");
    }

    @GetMapping(value = "/", produces = MediaType.TEXT_HTML_VALUE)
    public String home(Principal principal, CsrfToken csrf) {
        var user = store.findById(principal.getName()).orElseThrow();
        return layout("Home", """
            <h1>Acme Desk</h1>
            <p>Signed in as <strong>%s</strong> (%s).</p>
            <form method="post" action="/logout">
              <input type="hidden" name="%s" value="%s">
              <button type="submit" class="secondary">Sign out</button>
            </form>
            """.formatted(
                esc(user.name()), esc(user.email()),
                esc(csrf.getParameterName()), esc(csrf.getToken())
            ));
    }

    @GetMapping(value = "/login", produces = MediaType.TEXT_HTML_VALUE)
    public String login(@RequestParam(required = false) String error, CsrfToken csrf) {
        String errHtml = error != null ? "<div class=\"error\">Invalid email or password.</div>" : "";
        return layout("Sign in", """
            <h1>Acme Desk</h1>
            <p>Sign in with your existing Acme Desk account.</p>
            %s
            <form method="post" action="/login">
              <input type="hidden" name="%s" value="%s">
              <label for="email">Email</label>
              <input id="email" name="email" type="email" required placeholder="alice@acme.example">
              <label for="password">Password</label>
              <input id="password" name="password" type="password" required>
              <button type="submit" class="primary">Sign in</button>
            </form>
            """.formatted(errHtml, esc(csrf.getParameterName()), esc(csrf.getToken())));
    }

    @GetMapping(value = "/oauth/consent", produces = MediaType.TEXT_HTML_VALUE)
    public String consent(
        Principal principal,
        @RequestParam("client_id") String clientId,
        @RequestParam("scope") String scope,
        @RequestParam("state") String state,
        CsrfToken csrf
    ) {
        var user = store.findById(principal.getName()).orElseThrow();
        List<String> scopes = Arrays.stream(scope.split("\\s+")).filter(s -> !s.isBlank()).toList();
        StringBuilder scopeChecks = new StringBuilder();
        for (String s : scopes) {
            scopeChecks.append("<li><label><input type=\"checkbox\" name=\"scope\" value=\"")
                .append(esc(s))
                .append("\" checked> <code>")
                .append(esc(s))
                .append("</code></label></li>");
        }
        return layout("Authorize", """
            <h1>Authorize %s</h1>
            <p>Signed in as <strong>%s</strong>.</p>
            <p>This application requests the following permissions:</p>
            <form method="post" action="/oauth/authorize">
              <input type="hidden" name="%s" value="%s">
              <input type="hidden" name="client_id" value="%s">
              <input type="hidden" name="state" value="%s">
              <ul>%s</ul>
              <button type="submit" name="decision" value="approve" class="primary">Allow</button>
            </form>
            <form method="post" action="/oauth/authorize" style="margin-top:8px">
              <input type="hidden" name="%s" value="%s">
              <input type="hidden" name="client_id" value="%s">
              <input type="hidden" name="state" value="%s">
              <button type="submit" name="decision" value="deny" class="secondary" style="margin-left:0">Deny</button>
            </form>
            """.formatted(
                esc(clientId), esc(user.email()),
                esc(csrf.getParameterName()), esc(csrf.getToken()),
                esc(clientId), esc(state), scopeChecks,
                esc(csrf.getParameterName()), esc(csrf.getToken()),
                esc(clientId), esc(state)
            ));
    }

    @GetMapping("/oauth/userinfo")
    public ResponseEntity<?> userinfo(HttpServletRequest request) {
        OAuth2Authorization auth = resolveActiveAccessToken(request);
        if (auth == null) {
            return ResponseEntity.status(HttpStatus.UNAUTHORIZED).body(Map.of("error", "invalid_token"));
        }
        // UNIWORK-HOOK:userinfo-claims
        // Map the existing product user record to standard OIDC userinfo claims.
        var user = store.findById(auth.getPrincipalName()).orElse(null);
        if (user == null) {
            return ResponseEntity.status(HttpStatus.UNAUTHORIZED).body(Map.of("error", "invalid_token"));
        }
        return ResponseEntity.ok(Map.of(
            "sub", user.id(),
            "preferred_username", user.username(),
            "email", user.email(),
            "name", user.name()
        ));
    }

    @GetMapping("/v1/items")
    public ResponseEntity<?> listItems(HttpServletRequest request) {
        // UNIWORK-HOOK:api-token-auth
        // Validate Bearer reference token against OAuth2AuthorizationService (revoked tokens
        // fail immediately) and verify client_id == UNIWORK_CLIENT_ID and items.read scope.
        OAuth2Authorization auth = resolveActiveAccessToken(request);
        if (auth == null) {
            return ResponseEntity.status(HttpStatus.UNAUTHORIZED).body(Map.of("error", "invalid_token"));
        }
        RegisteredClient client = clientRepository.findById(auth.getRegisteredClientId());
        if (client == null
            || !securityConfig.getUniworkClientId().equals(client.getClientId())
            || !auth.getAuthorizedScopes().contains("items.read")) {
            return ResponseEntity.status(HttpStatus.FORBIDDEN).body(Map.of("error", "insufficient_scope"));
        }
        var items = store.listItemsForUser(auth.getPrincipalName());
        return ResponseEntity.ok(Map.of("data", items, "total", items.size()));
    }

    private OAuth2Authorization resolveActiveAccessToken(HttpServletRequest request) {
        String header = request.getHeader(HttpHeaders.AUTHORIZATION);
        if (header == null || !header.startsWith("Bearer ")) {
            return null;
        }
        String raw = header.substring("Bearer ".length()).trim();
        if (raw.isEmpty()) {
            return null;
        }
        OAuth2Authorization auth = authorizationService.findByToken(raw, OAuth2TokenType.ACCESS_TOKEN);
        if (auth == null || auth.getAccessToken() == null || !auth.getAccessToken().isActive()) {
            return null;
        }
        return auth;
    }

    private static String esc(String s) {
        return HtmlUtils.htmlEscape(s == null ? "" : s);
    }

    private static String layout(String title, String body) {
        return """
            <!doctype html>
            <html lang="en">
            <head>
              <meta charset="utf-8">
              <title>%s — Acme Desk</title>
              <style>
                body { font-family: system-ui, sans-serif; max-width: 440px; margin: 48px auto; padding: 0 16px; color: #1f2937; }
                .card { border: 1px solid #e5e7eb; border-radius: 8px; padding: 24px; }
                label { display: block; margin-top: 12px; font-weight: 600; font-size: 14px; }
                input[type=email], input[type=password] { width: 100%%; box-sizing: border-box; padding: 8px; margin-top: 4px; border: 1px solid #d1d5db; border-radius: 4px; }
                button { margin-top: 16px; padding: 10px 16px; border: 0; border-radius: 4px; cursor: pointer; font-weight: 600; }
                .primary { background: #2666d4; color: #fff; }
                .secondary { background: #e5e7eb; color: #111827; margin-left: 8px; }
                .error { color: #b91c1c; background: #fee2e2; padding: 8px 12px; border-radius: 4px; margin-bottom: 12px; }
              </style>
            </head>
            <body><div class="card">%s</div></body>
            </html>
            """.formatted(esc(title), body);
    }
}
