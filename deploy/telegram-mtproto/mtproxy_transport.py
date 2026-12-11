"""Telethon adapter for Telegram FakeTLS MTProxy connections."""

from __future__ import annotations

import base64
from urllib.parse import parse_qs, urlparse

from tgnet.connection.faketls import TgNetConnectionTls


def decode_faketls_secret(value: str | bytes) -> bytes:
    """Decode a FakeTLS secret from hex, base64url, or a t.me proxy link."""
    if isinstance(value, bytes):
        secret = value
    else:
        raw = value.strip()
        if "://" in raw:
            values = parse_qs(urlparse(raw).query).get("secret", [])
            if not values:
                raise ValueError("MTProxy link does not contain a secret")
            raw = values[0].strip()

        try:
            secret = bytes.fromhex(raw)
        except ValueError:
            try:
                secret = base64.urlsafe_b64decode(raw + "=" * (-len(raw) % 4))
            except (ValueError, TypeError) as exc:
                raise ValueError("MTProxy secret is neither hex nor base64url") from exc

    if len(secret) <= 17 or secret[0] != 0xEE:
        raise ValueError("Only FakeTLS MTProxy secrets with the ee marker are supported")

    try:
        domain = secret[17:].decode("ascii")
    except UnicodeDecodeError as exc:
        raise ValueError("FakeTLS secret contains an invalid camouflage domain") from exc
    if not domain:
        raise ValueError("FakeTLS secret does not contain a camouflage domain")

    return secret


def faketls_domain(secret: bytes) -> str:
    """Return the public camouflage domain embedded in a validated secret."""
    return decode_faketls_secret(secret)[17:].decode("ascii")


class TelethonFakeTLSConnection(TgNetConnectionTls):
    """Map Telethon's MTProxy tuple to tgnet's FakeTLS connection class.

    Telethon gives a connection class the Telegram DC address and keeps the
    actual MTProxy address in ``proxy``. The upstream tgnet class expects the
    proxy address and secret directly, so this small adapter bridges the two
    constructor contracts.
    """

    def __init__(
        self,
        ip,
        port,
        dc_id,
        *,
        loggers,
        proxy=None,
        local_addr=None,
    ):
        if not proxy or len(proxy) < 3:
            raise ValueError("MTProxy host, port, and secret are required")

        proxy_host, proxy_port, raw_secret = proxy[:3]
        secret = decode_faketls_secret(raw_secret)
        super().__init__(
            proxy_host,
            int(proxy_port),
            dc_id,
            loggers=loggers,
            local_addr=local_addr,
            secret=secret,
        )
