using System.Security.Cryptography;

namespace AuthSampleDotnet;

public sealed record DemoUser(string Id, string Email, string Username, string Name, string PasswordHash);

public sealed record DemoItem(string Id, string Title, string Status, string OwnerId);

// Existing product user & item store (replace with your own database/ORM).
// DEMO ONLY: these accounts and passwords are public. Remove them before you go live.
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

    private static string HashPassword(string plain, byte[]? salt = null)
    {
        salt ??= RandomNumberGenerator.GetBytes(16);
        var hash = Rfc2898DeriveBytes.Pbkdf2(plain, salt, 210_000, HashAlgorithmName.SHA512, 32);
        return $"{Convert.ToHexString(salt)}:{Convert.ToHexString(hash)}";
    }

    public static DemoUser? Authenticate(string? email, string? password)
    {
        if (string.IsNullOrWhiteSpace(email) || password is null)
            return null;
        var user = Users.FirstOrDefault(u => u.Email.Equals(email.Trim(), StringComparison.OrdinalIgnoreCase));
        if (user is null)
            return null;
        var parts = user.PasswordHash.Split(':');
        var candidate = HashPassword(password, Convert.FromHexString(parts[0])).Split(':')[1];
        return CryptographicOperations.FixedTimeEquals(
            Convert.FromHexString(parts[1]),
            Convert.FromHexString(candidate))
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
