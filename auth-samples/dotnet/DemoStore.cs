using System.Security.Cryptography;
using System.Text;

namespace AuthSampleDotnet;

public sealed record DemoUser(string Id, string Email, string Username, string Name, string PasswordHash);

public sealed record DemoItem(string Id, string Title, string Status, string OwnerId);

// Existing product user & item store (replace with your own database/ORM).
public static class DemoStore
{
    public static readonly IReadOnlyList<DemoUser> Users =
    [
        new("user-alice", "alice@acme.example", "alice", "Alice Nguyen", HashPassword("demo-pass-123")),
        new("user-bob", "bob@acme.example", "bob", "Bob Tran", HashPassword("demo-pass-456")),
    ];

    public static readonly IReadOnlyList<DemoItem> Items =
    [
        new("TK-101", "Renew SSL certificate", "open", "user-alice"),
        new("TK-102", "Review Q4 onboarding checklist", "done", "user-alice"),
        new("TK-201", "Audit billing webhooks", "open", "user-bob"),
    ];

    private static string HashPassword(string plain)
    {
        var bytes = SHA256.HashData(Encoding.UTF8.GetBytes($"acme-demo:{plain}"));
        return Convert.ToHexString(bytes);
    }

    public static DemoUser? Authenticate(string? email, string? password)
    {
        if (string.IsNullOrWhiteSpace(email) || password is null)
            return null;
        var user = Users.FirstOrDefault(u => u.Email.Equals(email.Trim(), StringComparison.OrdinalIgnoreCase));
        if (user is null)
            return null;
        var candidate = HashPassword(password);
        return CryptographicOperations.FixedTimeEquals(
            Encoding.UTF8.GetBytes(user.PasswordHash),
            Encoding.UTF8.GetBytes(candidate))
            ? user
            : null;
    }

    public static DemoUser? FindById(string? id) =>
        Users.FirstOrDefault(u => u.Id == id);

    public static IReadOnlyList<object> ListItemsForUser(string userId) =>
        Items.Where(i => i.OwnerId == userId)
            .Select(i => (object)new { id = i.Id, title = i.Title, status = i.Status })
            .ToList();
}
