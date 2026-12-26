"""Prüfung von Ed25519 in scripts/verify-release.py: Beispiele aus RFC 8032 (7.1), dazu veränderte.   python3 -I tests/ed25519_test.py <verify-release.py>"""
import importlib.util
import sys

spec = importlib.util.spec_from_file_location('v', sys.argv[1])
v = importlib.util.module_from_spec(spec)
spec.loader.exec_module(v)
RFC = [
    ('d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a', '',
     'e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e065224901555fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b'),
    ('3d4017c3e843895a92b70aa74d1b7ebc9c982ccf2ec4968cc0cd55f12af4660c', '72',
     '92a009a9f0d4cab8720e820b5f642540a2b27b5416503f8fb3762223ebdb69da085ac1e43e15996e458f3613d0f11d8c387b2eaeb4302aeeb00d291612bb0c00'),
    ('fc51cd8e6218a1a38da47ed00230f0580816ed13ba3303ac5deb911548908025', 'af82',
     '6291d657deec24024827e69c3abe01a30ce548a284743a445e3680d7db5ac3ac18ff9b538d16f290ae67f760984dc6594a7c15e9716ed28dc027beceea1ec40a'),
]
bad = 0
for pub, msg, sig in ((bytes.fromhex(x) for x in t) for t in RFC):
    s = int.from_bytes(sig[32:], 'little')
    flip = bytes([sig[0] ^ 1]) + sig[1:]
    malleable = sig[:32] + (s + v.L).to_bytes(32, 'little')  # gleiche Gleichung, zweite Schreibweise
    want = [(pub, msg, sig, True), (pub, msg + b'x', sig, False), (pub, msg, flip, False), (pub, msg, malleable, False),
            (pub, msg, sig[:63], False), (b'\xff' * 32, msg, sig, False), (pub[:31], msg, sig, False)]
    bad += sum(v.ed25519_ok(p, m, g) != w for p, m, g, w in want)
print('Fehler:', bad)
sys.exit(bad != 0)
