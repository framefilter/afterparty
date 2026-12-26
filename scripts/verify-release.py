"""Prüft ein Release-Paket: Signatur (.sig, Format src/relsign/release) über Version, Ziel und Prüfsumme, und die Prüfsumme.
Nur Python-Standardbibliothek, damit eine Installation weder Go noch Docker braucht. Gibt "<version> <ziel>" aus.

    python3 -I scripts/verify-release.py <öffentlicher-schlüssel-base64> <paket> <sig>
"""
import base64
import binascii
import hashlib
import re
import sys

# Ed25519 (RFC 8032), nur Prüfen: alles hier ist öffentlich, konstante Laufzeit ist nicht nötig
P = 2**255 - 19
L = 2**252 + 27742317777372353535851937790883648493
D = -121665 * pow(121666, P - 2, P) % P
ROOT = pow(2, (P - 1) // 4, P)
HEADER = 'afterparty-release-v2'


def add(p, q):
    a, b = (p[1] - p[0]) * (q[1] - q[0]) % P, (p[1] + p[0]) * (q[1] + q[0]) % P
    c, d = 2 * p[3] * q[3] * D % P, 2 * p[2] * q[2] % P
    e, f, g, h = b - a, d - c, d + c, b + a
    return e * f % P, g * h % P, f * g % P, e * h % P


def mul(n, p):
    q = (0, 1, 1, 0)
    while n:
        if n & 1:
            q = add(q, p)
        p, n = add(p, p), n >> 1
    return q


def point(b):
    """Punkt aus 32 Byte, None wenn keiner"""
    y = int.from_bytes(b, 'little')
    sign, y = y >> 255, y & (1 << 255) - 1
    if y >= P:
        return None
    x2 = (y * y - 1) * pow(D * y * y + 1, P - 2, P) % P
    x = pow(x2, (P + 3) // 8, P)
    if (x * x - x2) % P:
        x = x * ROOT % P
    if (x * x - x2) % P or (x == 0 and sign):
        return None
    if x & 1 != sign:
        x = P - x
    return x, y, 1, x * y % P


def pack(p):
    z = pow(p[2], P - 2, P)
    x, y = p[0] * z % P, p[1] * z % P
    return (y | (x & 1) << 255).to_bytes(32, 'little')


BASE = point((4 * pow(5, P - 2, P) % P).to_bytes(32, 'little'))


def ed25519_ok(pub, msg, sig):
    a = point(pub) if len(pub) == 32 else None
    if a is None or len(sig) != 64:
        return False
    s = int.from_bytes(sig[32:], 'little')
    if s >= L:
        return False
    k = int.from_bytes(hashlib.sha512(sig[:32] + pub + msg).digest(), 'little') % L
    return pack(add(mul(s, BASE), mul(k, (P - a[0], a[1], 1, P - a[3])))) == sig[:32]


def manifest(sig, pub):
    """(version, ziel, sha256) aus einer .sig-Datei mit gültiger Unterschrift"""
    m = re.fullmatch(r'(' + HEADER + r'\nversion: ([A-Za-z0-9._+-]{1,64})\ntarget: ([A-Za-z0-9._+-]{1,64})\nsha256: ([0-9a-f]{64})\n)'
                     r'signature: ([A-Za-z0-9+/=]+)\n*', sig)
    if not m:
        raise ValueError('signature: unknown format (old package or damaged)')
    if not ed25519_ok(pub, m[1].encode(), base64.b64decode(m[5], validate=True)):
        raise ValueError('signature does not match: package modified or wrong key')
    return m[2], m[3], m[4]


def main(pub, pkg, sig):
    with open(sig, encoding='ascii') as f:
        version, target, want = manifest(f.read(), base64.b64decode(pub, validate=True))
    h = hashlib.sha256()
    with open(pkg, 'rb') as f:
        for b in iter(lambda: f.read(1 << 20), b''):
            h.update(b)
    if h.hexdigest() != want:
        raise ValueError('signature does NOT match the package')
    print(version, target)


if __name__ == '__main__':
    try:
        main(*sys.argv[1:4])
    except (OSError, ValueError, TypeError, binascii.Error) as e:
        sys.exit(f'verify-release: {e}')
