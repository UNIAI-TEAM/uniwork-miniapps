package com.uniworkos.samples;

import java.util.List;
import java.util.Map;
import java.util.Optional;
import org.springframework.stereotype.Component;

// Existing product user & item store (replace with your own database/repository).
@Component
public class DemoStore {
    public record DemoUser(String id, String email, String username, String name, String password) {}
    public record DemoItem(String id, String title, String status, String ownerId) {}

    private static final List<DemoUser> USERS = List.of(
        new DemoUser("user-alice", "alice@acme.example", "alice", "Alice Nguyen", "demo-pass-123"),
        new DemoUser("user-bob", "bob@acme.example", "bob", "Bob Tran", "demo-pass-456")
    );

    private static final List<DemoItem> ITEMS = List.of(
        new DemoItem("TK-101", "Renew SSL certificate", "open", "user-alice"),
        new DemoItem("TK-102", "Review Q4 onboarding checklist", "done", "user-alice"),
        new DemoItem("TK-201", "Audit billing webhooks", "open", "user-bob")
    );

    public Optional<DemoUser> findByEmail(String email) {
        if (email == null) return Optional.empty();
        String needle = email.trim().toLowerCase();
        return USERS.stream().filter(u -> u.email().equalsIgnoreCase(needle)).findFirst();
    }

    public Optional<DemoUser> findById(String id) {
        if (id == null) return Optional.empty();
        return USERS.stream().filter(u -> u.id().equals(id)).findFirst();
    }

    public List<Map<String, String>> listItemsForUser(String userId) {
        return ITEMS.stream()
            .filter(i -> i.ownerId().equals(userId))
            .map(i -> Map.of("id", i.id(), "title", i.title(), "status", i.status()))
            .toList();
    }
}
