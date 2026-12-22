package com.uniworkos.samples;

import jakarta.servlet.http.HttpServletRequest;
import java.security.SecureRandom;
import java.time.Instant;
import java.util.Base64;
import java.util.HashMap;
import java.util.Map;
import org.springframework.security.authentication.AuthenticationProvider;
import org.springframework.security.core.Authentication;
import org.springframework.security.core.AuthenticationException;
import org.springframework.security.oauth2.core.AuthorizationGrantType;
import org.springframework.security.oauth2.core.ClientAuthenticationMethod;
import org.springframework.security.oauth2.core.OAuth2AuthenticationException;
import org.springframework.security.oauth2.core.OAuth2ErrorCodes;
import org.springframework.security.oauth2.core.OAuth2RefreshToken;
import org.springframework.security.oauth2.core.endpoint.OAuth2ParameterNames;
import org.springframework.security.oauth2.server.authorization.OAuth2Authorization;
import org.springframework.security.oauth2.server.authorization.OAuth2AuthorizationService;
import org.springframework.security.oauth2.server.authorization.OAuth2TokenType;
import org.springframework.security.oauth2.server.authorization.authentication.OAuth2AccessTokenAuthenticationToken;
import org.springframework.security.oauth2.server.authorization.authentication.OAuth2AuthorizationCodeAuthenticationProvider;
import org.springframework.security.oauth2.server.authorization.authentication.OAuth2AuthorizationCodeAuthenticationToken;
import org.springframework.security.oauth2.server.authorization.authentication.OAuth2ClientAuthenticationToken;
import org.springframework.security.oauth2.server.authorization.client.RegisteredClient;
import org.springframework.security.oauth2.server.authorization.client.RegisteredClientRepository;
import org.springframework.security.web.authentication.AuthenticationConverter;
import org.springframework.util.StringUtils;

/**
 * Enables refresh_token issuance/exchange and revocation for public PKCE clients
 * (ClientAuthenticationMethod.NONE), which Spring Authorization Server 1.4 restricts
 * to confidential clients by default.
 */
public final class PublicClientSupport {
    private static final SecureRandom RNG = new SecureRandom();

    private PublicClientSupport() {}

    public static AuthenticationConverter publicClientFormConverter() {
        return (HttpServletRequest request) -> {
            if (request.getHeader("Authorization") != null) {
                return null;
            }
            String clientSecret = request.getParameter(OAuth2ParameterNames.CLIENT_SECRET);
            if (StringUtils.hasText(clientSecret)) {
                return null;
            }
            String clientId = request.getParameter(OAuth2ParameterNames.CLIENT_ID);
            if (!StringUtils.hasText(clientId)) {
                return null;
            }
            String grantType = request.getParameter(OAuth2ParameterNames.GRANT_TYPE);
            boolean isRefresh = AuthorizationGrantType.REFRESH_TOKEN.getValue().equals(grantType);
            boolean isRevoke = request.getRequestURI().endsWith("/oauth/revoke");
            if (!isRefresh && !isRevoke) {
                return null;
            }
            Map<String, Object> additional = new HashMap<>();
            request.getParameterMap().forEach((k, v) -> {
                if (!OAuth2ParameterNames.CLIENT_ID.equals(k) && v.length > 0) {
                    additional.put(k, v[0]);
                }
            });
            return new OAuth2ClientAuthenticationToken(clientId, ClientAuthenticationMethod.NONE, null, additional);
        };
    }

    public static AuthenticationProvider publicClientFormProvider(RegisteredClientRepository repo) {
        return new AuthenticationProvider() {
            @Override
            public Authentication authenticate(Authentication authentication) throws AuthenticationException {
                OAuth2ClientAuthenticationToken token = (OAuth2ClientAuthenticationToken) authentication;
                if (!ClientAuthenticationMethod.NONE.equals(token.getClientAuthenticationMethod())) {
                    return null;
                }
                Object grantType = token.getAdditionalParameters().get(OAuth2ParameterNames.GRANT_TYPE);
                if (AuthorizationGrantType.AUTHORIZATION_CODE.getValue().equals(grantType)) {
                    // Let Spring Authorization Server's built-in PKCE public client provider handle authorization_code.
                    return null;
                }
                String clientId = token.getPrincipal().toString();
                RegisteredClient client = repo.findByClientId(clientId);
                if (client == null || !client.getClientAuthenticationMethods().contains(ClientAuthenticationMethod.NONE)) {
                    throw new OAuth2AuthenticationException(OAuth2ErrorCodes.INVALID_CLIENT);
                }
                return new OAuth2ClientAuthenticationToken(client, ClientAuthenticationMethod.NONE, null);
            }

            @Override
            public boolean supports(Class<?> authentication) {
                return OAuth2ClientAuthenticationToken.class.isAssignableFrom(authentication);
            }
        };
    }

    public static AuthenticationProvider wrapAuthorizationCodeProvider(
        OAuth2AuthorizationCodeAuthenticationProvider delegate,
        OAuth2AuthorizationService authorizationService
    ) {
        return new AuthenticationProvider() {
            @Override
            public Authentication authenticate(Authentication authentication) throws AuthenticationException {
                Authentication result = delegate.authenticate(authentication);
                if (!(result instanceof OAuth2AccessTokenAuthenticationToken tokenAuth)) {
                    return result;
                }
                RegisteredClient client = tokenAuth.getRegisteredClient();
                if (tokenAuth.getRefreshToken() != null
                    || !client.getAuthorizationGrantTypes().contains(AuthorizationGrantType.REFRESH_TOKEN)) {
                    return result;
                }
                OAuth2Authorization existing = authorizationService.findByToken(
                    tokenAuth.getAccessToken().getTokenValue(),
                    OAuth2TokenType.ACCESS_TOKEN
                );
                if (existing == null) {
                    return result;
                }
                byte[] raw = new byte[32];
                RNG.nextBytes(raw);
                Instant now = Instant.now();
                OAuth2RefreshToken refreshToken = new OAuth2RefreshToken(
                    Base64.getUrlEncoder().withoutPadding().encodeToString(raw),
                    now,
                    now.plus(client.getTokenSettings().getRefreshTokenTimeToLive())
                );
                OAuth2Authorization updated = OAuth2Authorization.from(existing)
                    .refreshToken(refreshToken)
                    .build();
                authorizationService.save(updated);
                return new OAuth2AccessTokenAuthenticationToken(
                    client,
                    (Authentication) tokenAuth.getPrincipal(),
                    tokenAuth.getAccessToken(),
                    refreshToken,
                    tokenAuth.getAdditionalParameters()
                );
            }

            @Override
            public boolean supports(Class<?> authentication) {
                return OAuth2AuthorizationCodeAuthenticationToken.class.isAssignableFrom(authentication);
            }
        };
    }
}
