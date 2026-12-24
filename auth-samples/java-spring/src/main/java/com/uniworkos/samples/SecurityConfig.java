package com.uniworkos.samples;

import com.nimbusds.jose.jwk.JWKSet;
import com.nimbusds.jose.jwk.RSAKey;
import com.nimbusds.jose.jwk.source.ImmutableJWKSet;
import com.nimbusds.jose.jwk.source.JWKSource;
import com.nimbusds.jose.proc.SecurityContext;
import jakarta.servlet.FilterChain;
import jakarta.servlet.ServletException;
import jakarta.servlet.http.HttpServletRequest;
import jakarta.servlet.http.HttpServletRequestWrapper;
import jakarta.servlet.http.HttpServletResponse;
import jakarta.servlet.http.HttpSession;
import java.io.IOException;
import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.security.KeyPair;
import java.security.KeyPairGenerator;
import java.security.interfaces.RSAPrivateKey;
import java.security.interfaces.RSAPublicKey;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.Objects;
import java.util.function.Consumer;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.boot.web.servlet.FilterRegistrationBean;
import org.springframework.boot.web.servlet.ServletContextInitializer;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;
import org.springframework.core.Ordered;
import org.springframework.core.annotation.Order;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.security.authentication.AuthenticationProvider;
import org.springframework.security.config.annotation.web.builders.HttpSecurity;
import org.springframework.security.config.annotation.web.configurers.oauth2.server.authorization.OAuth2AuthorizationServerConfigurer;
import org.springframework.security.core.userdetails.User;
import org.springframework.security.core.userdetails.UserDetailsService;
import org.springframework.security.core.userdetails.UsernameNotFoundException;
import org.springframework.security.crypto.factory.PasswordEncoderFactories;
import org.springframework.security.crypto.password.PasswordEncoder;
import org.springframework.security.oauth2.core.AuthorizationGrantType;
import org.springframework.security.oauth2.core.ClientAuthenticationMethod;
import org.springframework.security.oauth2.core.OAuth2Error;
import org.springframework.security.oauth2.core.OAuth2ErrorCodes;
import org.springframework.security.oauth2.core.endpoint.OAuth2ParameterNames;
import org.springframework.security.oauth2.core.oidc.OidcScopes;
import org.springframework.security.oauth2.server.authorization.InMemoryOAuth2AuthorizationConsentService;
import org.springframework.security.oauth2.server.authorization.InMemoryOAuth2AuthorizationService;
import org.springframework.security.oauth2.server.authorization.OAuth2AuthorizationConsentService;
import org.springframework.security.oauth2.server.authorization.OAuth2AuthorizationService;
import org.springframework.security.oauth2.server.authorization.authentication.OAuth2AuthorizationCodeAuthenticationProvider;
import org.springframework.security.oauth2.server.authorization.authentication.OAuth2AuthorizationCodeRequestAuthenticationContext;
import org.springframework.security.oauth2.server.authorization.authentication.OAuth2AuthorizationCodeRequestAuthenticationException;
import org.springframework.security.oauth2.server.authorization.authentication.OAuth2AuthorizationCodeRequestAuthenticationToken;
import org.springframework.security.oauth2.server.authorization.authentication.OAuth2AuthorizationCodeRequestAuthenticationValidator;
import org.springframework.security.oauth2.server.authorization.client.InMemoryRegisteredClientRepository;
import org.springframework.security.oauth2.server.authorization.client.RegisteredClient;
import org.springframework.security.oauth2.server.authorization.client.RegisteredClientRepository;
import org.springframework.security.oauth2.server.authorization.settings.AuthorizationServerSettings;
import org.springframework.security.oauth2.server.authorization.settings.ClientSettings;
import org.springframework.security.oauth2.server.authorization.settings.OAuth2TokenFormat;
import org.springframework.security.oauth2.server.authorization.settings.TokenSettings;
import org.springframework.security.web.DefaultRedirectStrategy;
import org.springframework.security.web.RedirectStrategy;
import org.springframework.security.web.SecurityFilterChain;
import org.springframework.security.web.authentication.HttpStatusEntryPoint;
import org.springframework.security.web.authentication.LoginUrlAuthenticationEntryPoint;
import org.springframework.security.web.servlet.util.matcher.PathPatternRequestMatcher;
import org.springframework.security.web.util.matcher.AnyRequestMatcher;
import org.springframework.util.StringUtils;
import org.springframework.web.filter.ForwardedHeaderFilter;
import org.springframework.web.filter.OncePerRequestFilter;
import org.springframework.web.servlet.support.ServletUriComponentsBuilder;
import org.springframework.web.util.UriComponentsBuilder;

@Configuration
public class SecurityConfig {

    private final String publicUrl;
    private final String uniworkClientId;
    private final String uniworkRedirectUri;
    private final String otherAppClientId;
    private final String otherAppClientSecret;
    private final boolean trustProxy;

    public SecurityConfig(
        @Value("${PUBLIC_URL:http://127.0.0.1:8080}") String publicUrl,
        @Value("${UNIWORK_CLIENT_ID:uniwork-miniapp}") String uniworkClientId,
        @Value("${UNIWORK_REDIRECT_URI:https://uniworkos.com/api/v1/integrations/oauth/callback/auth-sample.example}") String uniworkRedirectUri,
        @Value("${OTHER_APP_CLIENT_ID:other-app}") String otherAppClientId,
        @Value("${OTHER_APP_CLIENT_SECRET:}") String otherAppClientSecret,
        @Value("${TRUST_PROXY:false}") boolean trustProxy
    ) {
        this.publicUrl = publicUrl.replaceAll("/+$", "");
        this.uniworkClientId = uniworkClientId;
        this.uniworkRedirectUri = uniworkRedirectUri;
        this.otherAppClientId = otherAppClientId;
        this.otherAppClientSecret = otherAppClientSecret == null ? "" : otherAppClientSecret.trim();
        this.trustProxy = trustProxy;
    }

    public String getUniworkClientId() {
        return uniworkClientId;
    }

    public String getPublicUrl() {
        return publicUrl;
    }

    @Bean
    public ServletContextInitializer sessionCookieConfig() {
        boolean isHttps = "https".equalsIgnoreCase(URI.create(publicUrl).getScheme());
        return servletContext -> {
            servletContext.getSessionCookieConfig().setHttpOnly(true);
            servletContext.getSessionCookieConfig().setSecure(isHttps);
        };
    }

    @Bean
    public FilterRegistrationBean<OncePerRequestFilter> publicUrlAlignmentFilter() {
        OncePerRequestFilter filter;
        if (trustProxy) {
            filter = new ForwardedHeaderFilter();
        } else {
            URI pub = URI.create(publicUrl);
            int port = pub.getPort() > 0 ? pub.getPort() : ("https".equalsIgnoreCase(pub.getScheme()) ? 443 : 80);
            filter = new OncePerRequestFilter() {
                @Override
                protected void doFilterInternal(HttpServletRequest req, HttpServletResponse res, FilterChain chain)
                    throws ServletException, IOException {
                    HttpServletRequest wrapped = new HttpServletRequestWrapper(req) {
                        @Override
                        public String getScheme() { return pub.getScheme(); }
                        @Override
                        public String getServerName() { return pub.getHost(); }
                        @Override
                        public int getServerPort() { return port; }
                        @Override
                        public boolean isSecure() { return "https".equalsIgnoreCase(pub.getScheme()); }
                    };
                    chain.doFilter(wrapped, res);
                }
            };
        }
        FilterRegistrationBean<OncePerRequestFilter> reg = new FilterRegistrationBean<>(filter);
        reg.setOrder(Ordered.HIGHEST_PRECEDENCE);
        return reg;
    }

    @Bean
    public static PasswordEncoder passwordEncoder() {
        return PasswordEncoderFactories.createDelegatingPasswordEncoder();
    }

    @Bean
    public FilterRegistrationBean<OncePerRequestFilter> authorizeMethodGuardFilter() {
        OncePerRequestFilter filter = new OncePerRequestFilter() {
            @Override
            protected void doFilterInternal(
                HttpServletRequest request,
                HttpServletResponse response,
                FilterChain filterChain
            ) throws ServletException, IOException {
                if ("/oauth/authorize".equals(request.getRequestURI())
                    && !"GET".equals(request.getMethod())
                    && !"POST".equals(request.getMethod())) {
                    response.setHeader("Allow", "GET, POST");
                    response.setStatus(HttpServletResponse.SC_METHOD_NOT_ALLOWED);
                    return;
                }
                // UniWork sends prompt=login when a person wants to change accounts: sign the current one
                // out and come back without the parameter, so that your login page is shown.
                if ("/oauth/authorize".equals(request.getRequestURI())
                    && "GET".equals(request.getMethod())
                    && List.of(Objects.requireNonNullElse(request.getParameter("prompt"), "").split(" ")).contains("login")) {
                    HttpSession session = request.getSession(false);
                    if (session != null) {
                        session.invalidate();
                    }
                    response.sendRedirect(ServletUriComponentsBuilder.fromRequest(request)
                        .replaceQueryParam("prompt")
                        .build(true)
                        .toUriString());
                    return;
                }
                filterChain.doFilter(request, response);
            }
        };
        FilterRegistrationBean<OncePerRequestFilter> bean = new FilterRegistrationBean<>(filter);
        bean.setOrder(Ordered.HIGHEST_PRECEDENCE + 1);
        return bean;
    }

    @Bean
    public UserDetailsService userDetailsService(DemoStore store) {
        // UNIWORK-HOOK:session-user
        // Connect Spring Security's form login to your existing user table.
        return email -> store.findByEmail(email)
            .map(u -> User.withUsername(u.id())
                .password(u.passwordHash())
                .roles("USER")
                .build())
            .orElseThrow(() -> new UsernameNotFoundException("User not found"));
    }

    @Bean
    public OAuth2AuthorizationService authorizationService() {
        return new InMemoryOAuth2AuthorizationService();
    }

    @Bean
    public OAuth2AuthorizationConsentService authorizationConsentService() {
        return new InMemoryOAuth2AuthorizationConsentService();
    }

    @Bean
    public RegisteredClientRepository registeredClientRepository(PasswordEncoder encoder) {
        // UNIWORK-HOOK:uniwork-client-config
        // Single pre-registered public client for UniWork; dynamic registration is disabled.
        // Redirect URI is read from UNIWORK_REDIRECT_URI and compared literally (RFC 9700 §4.4.2.2).
        // The id has to stay the same: stored tokens point to it.
        RegisteredClient uniworkClient = RegisteredClient.withId(uniworkClientId)
            .clientId(uniworkClientId)
            .clientName("UniWork Miniapp")
            .clientAuthenticationMethod(ClientAuthenticationMethod.NONE)
            .authorizationGrantType(AuthorizationGrantType.AUTHORIZATION_CODE)
            .authorizationGrantType(AuthorizationGrantType.REFRESH_TOKEN)
            .redirectUri(uniworkRedirectUri)
            .scope(OidcScopes.OPENID)
            .scope(OidcScopes.PROFILE)
            .scope(OidcScopes.EMAIL)
            .scope("offline_access")
            .scope("items.read")
            .clientSettings(ClientSettings.builder()
                .requireProofKey(true)
                .requireAuthorizationConsent(true)
                .build())
            .tokenSettings(TokenSettings.builder()
                .accessTokenFormat(OAuth2TokenFormat.REFERENCE)
                .accessTokenTimeToLive(Duration.ofHours(1))
                .refreshTokenTimeToLive(Duration.ofDays(30))
                .reuseRefreshTokens(false)
                .build())
            .build();

        List<RegisteredClient> clients = new ArrayList<>();
        clients.add(uniworkClient);
        if (StringUtils.hasText(otherAppClientSecret)) {
            RegisteredClient otherAppClient = RegisteredClient.withId(otherAppClientId)
                .clientId(otherAppClientId)
                .clientSecret(encoder.encode(otherAppClientSecret))
                .clientName("Other App (Negative Test)")
                .clientAuthenticationMethod(ClientAuthenticationMethod.CLIENT_SECRET_POST)
                .clientAuthenticationMethod(ClientAuthenticationMethod.CLIENT_SECRET_BASIC)
                .authorizationGrantType(AuthorizationGrantType.CLIENT_CREDENTIALS)
                .scope("other.read")
                .tokenSettings(TokenSettings.builder()
                    .accessTokenFormat(OAuth2TokenFormat.REFERENCE)
                    .accessTokenTimeToLive(Duration.ofMinutes(10))
                    .build())
                .build();
            clients.add(otherAppClient);
        }

        return new InMemoryRegisteredClientRepository(clients);
    }

    @Bean
    public JWKSource<SecurityContext> jwkSource() throws Exception {
        KeyPairGenerator gen = KeyPairGenerator.getInstance("RSA");
        gen.initialize(2048);
        KeyPair kp = gen.generateKeyPair();
        RSAKey rsaKey = new RSAKey.Builder((RSAPublicKey) kp.getPublic())
            .privateKey((RSAPrivateKey) kp.getPrivate())
            .keyID("acme-demo-rs256")
            .build();
        return new ImmutableJWKSet<>(new JWKSet(rsaKey));
    }

    @Bean
    public AuthorizationServerSettings authorizationServerSettings() {
        return AuthorizationServerSettings.builder()
            .issuer(publicUrl)
            .authorizationEndpoint("/oauth/authorize")
            .tokenEndpoint("/oauth/token")
            .tokenRevocationEndpoint("/oauth/revoke")
            // Keep SAS's built-in JWT userinfo endpoint off /oauth/userinfo so
            // WebControllers.userinfo() can validate opaque reference tokens directly.
            .oidcUserInfoEndpoint("/oauth/oidc-userinfo")
            .build();
    }

    @Bean
    @Order(1)
    public SecurityFilterChain authorizationServerFilterChain(
        HttpSecurity http,
        RegisteredClientRepository registeredClientRepository,
        OAuth2AuthorizationService authorizationService
    ) throws Exception {
        OAuth2AuthorizationServerConfigurer authServer = new OAuth2AuthorizationServerConfigurer();
        RedirectStrategy redirectStrategy = new DefaultRedirectStrategy();
        Consumer<OAuth2AuthorizationCodeRequestAuthenticationContext> exactRedirectValidator =
            SecurityConfig::validateExactRedirectUri;

        http.securityMatcher(authServer.getEndpointsMatcher())
            .headers(headers -> headers
                .frameOptions(frame -> frame.deny())
                .contentSecurityPolicy(csp -> csp.policyDirectives("frame-ancestors 'none'")))
            .with(authServer, server -> server
                .oidc(oidc -> oidc.providerConfigurationEndpoint(p -> p
                    .providerConfigurationCustomizer(builder -> builder
                        .claim("authorization_response_iss_parameter_supported", true)
                        .claim("userinfo_endpoint", publicUrl + "/oauth/userinfo"))))
                .authorizationServerMetadataEndpoint(meta -> meta
                    .authorizationServerMetadataCustomizer(builder ->
                        builder.claim("authorization_response_iss_parameter_supported", true)
                            .claim("userinfo_endpoint", publicUrl + "/oauth/userinfo")
                    ))
                .clientAuthentication(clientAuth -> clientAuth
                    .authenticationConverter(PublicClientSupport.publicClientFormConverter())
                    .authenticationProvider(PublicClientSupport.publicClientFormProvider(registeredClientRepository)))
                .authorizationEndpoint(authz -> authz
                    .consentPage("/oauth/consent")
                    // Replace Spring's default redirect_uri validator (which allows any loopback port
                    // per RFC 8252 §7.3) with exact string equality for every authorize request.
                    .authorizationCodeRequestAuthenticationValidator(exactRedirectValidator.andThen(
                        OAuth2AuthorizationCodeRequestAuthenticationValidator.DEFAULT_SCOPE_VALIDATOR))
                    .authorizationResponseHandler((request, response, authentication) -> {
                        OAuth2AuthorizationCodeRequestAuthenticationToken authToken =
                            (OAuth2AuthorizationCodeRequestAuthenticationToken) authentication;
                        UriComponentsBuilder uri = UriComponentsBuilder.fromUriString(authToken.getRedirectUri())
                            .queryParam(OAuth2ParameterNames.CODE, encodeParam(authToken.getAuthorizationCode().getTokenValue()))
                            .queryParam("iss", encodeParam(publicUrl));
                        if (StringUtils.hasText(authToken.getState())) {
                            uri.queryParam(OAuth2ParameterNames.STATE, encodeParam(authToken.getState()));
                        }
                        redirectStrategy.sendRedirect(request, response, uri.build(true).toUriString());
                    })
                    .errorResponseHandler((request, response, exception) -> {
                        if (exception instanceof OAuth2AuthorizationCodeRequestAuthenticationException authEx) {
                            OAuth2Error error = authEx.getError();
                            OAuth2AuthorizationCodeRequestAuthenticationToken reqToken =
                                authEx.getAuthorizationCodeRequestAuthentication();
                            if (reqToken != null && StringUtils.hasText(reqToken.getRedirectUri())) {
                                UriComponentsBuilder uri = UriComponentsBuilder.fromUriString(reqToken.getRedirectUri())
                                    .queryParam(OAuth2ParameterNames.ERROR, encodeParam(error.getErrorCode()))
                                    .queryParam("iss", encodeParam(publicUrl));
                                if (StringUtils.hasText(error.getDescription())) {
                                    uri.queryParam(OAuth2ParameterNames.ERROR_DESCRIPTION, encodeParam(error.getDescription()));
                                }
                                if (StringUtils.hasText(reqToken.getState())) {
                                    uri.queryParam(OAuth2ParameterNames.STATE, encodeParam(reqToken.getState()));
                                }
                                redirectStrategy.sendRedirect(request, response, uri.build(true).toUriString());
                                return;
                            }
                            response.sendError(HttpServletResponse.SC_BAD_REQUEST, error.toString());
                            return;
                        }
                        response.sendError(HttpServletResponse.SC_BAD_REQUEST, exception.getMessage());
                    }))
                .tokenEndpoint(token -> token
                    .authenticationProviders(providers -> {
                        List<AuthenticationProvider> updated = new ArrayList<>();
                        for (AuthenticationProvider p : providers) {
                            if (p instanceof OAuth2AuthorizationCodeAuthenticationProvider codeProvider) {
                                updated.add(PublicClientSupport.wrapAuthorizationCodeProvider(codeProvider, authorizationService));
                            } else {
                                updated.add(p);
                            }
                        }
                        providers.clear();
                        providers.addAll(updated);
                    }))
            )
            .authorizeHttpRequests(auth -> auth.anyRequest().authenticated())
            .exceptionHandling(ex -> ex
                // UNIWORK-HOOK:login-redirect
                // Send unauthenticated /oauth/authorize requests to the existing /login page;
                // API endpoints (such as unauthenticated POST /oauth/revoke) receive HTTP 401.
                .defaultAuthenticationEntryPointFor(
                    new LoginUrlAuthenticationEntryPoint("/login"),
                    PathPatternRequestMatcher.withDefaults().matcher("/oauth/authorize")
                )
                .defaultAuthenticationEntryPointFor(
                    new HttpStatusEntryPoint(HttpStatus.UNAUTHORIZED),
                    AnyRequestMatcher.INSTANCE
                ));

        return http.build();
    }

    @Bean
    @Order(2)
    public SecurityFilterChain appSecurityFilterChain(HttpSecurity http) throws Exception {
        http.headers(headers -> headers
                .frameOptions(frame -> frame.deny())
                .contentSecurityPolicy(csp -> csp.policyDirectives("frame-ancestors 'none'")))
            .authorizeHttpRequests(auth -> auth
                .requestMatchers("/health", "/login", "/v1/items", "/oauth/userinfo", "/.well-known/**", "/error").permitAll()
                .anyRequest().authenticated())
            .csrf(csrf -> csrf.ignoringRequestMatchers("/v1/items", "/oauth/userinfo"))
            .formLogin(form -> form
                .loginPage("/login")
                .loginProcessingUrl("/login")
                .usernameParameter("email")
                .passwordParameter("password")
                .defaultSuccessUrl("/", false)
                .permitAll())
            .logout(logout -> logout
                .logoutUrl("/logout")
                .logoutSuccessUrl("/login"));

        return http.build();
    }

    private static void validateExactRedirectUri(OAuth2AuthorizationCodeRequestAuthenticationContext context) {
        OAuth2AuthorizationCodeRequestAuthenticationToken authRequest = context.getAuthentication();
        RegisteredClient registeredClient = context.getRegisteredClient();
        String requestedRedirectUri = authRequest.getRedirectUri();
        if (!StringUtils.hasText(requestedRedirectUri)
            || !registeredClient.getRedirectUris().contains(requestedRedirectUri)) {
            OAuth2Error error = new OAuth2Error(
                OAuth2ErrorCodes.INVALID_REQUEST,
                "OAuth 2.0 Parameter: " + OAuth2ParameterNames.REDIRECT_URI,
                "https://datatracker.ietf.org/doc/html/rfc6749#section-4.1.2.1"
            );
            throw new OAuth2AuthorizationCodeRequestAuthenticationException(error, null);
        }
    }

    private static String encodeParam(String value) {
        return URLEncoder.encode(value, StandardCharsets.UTF_8).replace("+", "%20");
    }
}
