import base64
import unittest
from unittest.mock import AsyncMock, Mock

from telethon import errors, events, types
from adapter import deliver, envelope, event_key
from mtproxy_transport import decode_faketls_secret


class AdapterTest(unittest.IsolatedAsyncioTestCase):
    async def test_real_callback_shapes(self):
        for peer, expected in [(types.PeerUser(17), "17"), (types.PeerChat(23), "-23"),
                               (types.PeerChannel(37), "-1000000000037")]:
            update = types.UpdateBotCallbackQuery(query_id=2**63-1, user_id=17, peer=peer,
                                                  msg_id=91, chat_instance=1, data=b"ack:grp")
            event = events.CallbackQuery.build(update)
            event.get_message = AsyncMock(return_value=None)
            data = envelope(event, 123, True)
            self.assertEqual((data["chat_id"], data["user_id"], data["message_id"], data["text"]),
                             (expected, "17", 91, ""))
            self.assertEqual(event_key(data), "123/callback/9223372036854775807")
            self.assertEqual(base64.b64decode(data["data"]), b"ack:grp")

    async def test_expired_answer_still_edits(self):
        client, callback = AsyncMock(), AsyncMock()
        callback.answer.side_effect = errors.QueryIdInvalidError(None)
        data = {"kind": "callback", "chat_id": "-23", "message_id": 91, "text": "old"}
        action = {"method": "editMessageText", "chat_id": "-23", "message_id": 91,
                  "text": "new", "reply_markup": {"inline_keyboard": [
                      [{"text": "↩️ Undo acknowledge", "callback_data": "unack:grp"}],
                      [{"text": "📋 Create issue", "callback_data": "issue:n1"},
                       {"text": "🔍 Runbooks", "url": "https://git.example/Rule.md"}]]}}
        await deliver(client, data, {"answer": "Acknowledged", "action": action}, callback, "123/callback/1")
        callback.answer.assert_awaited_once_with("Acknowledged")
        client.edit_message.assert_awaited_once()
        args = client.edit_message.await_args
        self.assertEqual(args.args, (-23, 91, "new"))
        rows = args.kwargs["buttons"]
        self.assertEqual(rows[0][0].type.data, b"unack:grp")
        self.assertEqual(rows[1][0].text, "📋 Create issue")
        self.assertEqual(rows[1][1].text, "🔍 Runbooks")
        self.assertEqual(rows[1][0].type.data, b"issue:n1")
        self.assertEqual(rows[1][1].type.url, "https://git.example/Rule.md")

    async def test_message_without_text(self):
        event = Mock(chat_id=17, sender_id=17, is_private=True, raw_text="", id=99)
        self.assertIsNone(envelope(event, 123, False))
        event.raw_text = "/alerts"
        self.assertEqual(event_key(envelope(event, 123, False)), "123/message/17/99")

    def test_proxy_secret(self):
        raw = bytes.fromhex("ee" + "12"*16) + b"example.org"
        self.assertEqual(decode_faketls_secret("https://t.me/proxy?secret=" + raw.hex()), raw)
        with self.assertRaises(ValueError):
            decode_faketls_secret("dd" + "12"*16)

    async def test_restart_after_go_commit_and_after_answer(self):
        import asyncio
        import json
        import sqlite3
        from unittest.mock import patch
        from adapter import initialize_inbox, process
        data = dict(kind="callback", bot_id="9", query_id="11", chat_id="17", message_id=91,
                    text="old", text_loaded=True, data="YWNrOmdycA==")
        result = dict(answer="ok", action=dict(method="editMessageText", chat_id="17",
                                              message_id=91, text="new"))
        client = AsyncMock()
        key = event_key(data)
        for saved, attempted in [(None, 0), (json.dumps(result), 1)]:
            with self.subTest(saved=bool(saved)):
                db = sqlite3.connect(":memory:", isolation_level=None)
                initialize_inbox(db)
                db.execute("INSERT INTO events VALUES(?,?,?,?)", (key,json.dumps(data),saved,attempted))
                with patch("adapter.api_request", return_value=result) as api:
                    task = asyncio.create_task(process(client, db, asyncio.Event(), {}))
                    try:
                        async with asyncio.timeout(3):
                            while db.execute("SELECT payload FROM events").fetchone()[0] is not None:
                                await asyncio.sleep(.01)
                    finally:
                        task.cancel()
                        with self.assertRaises(asyncio.CancelledError):
                            await task
                        db.close()
                self.assertEqual(api.call_count, int(not attempted))
                self.assertEqual(client.await_count, int(not attempted))
                client.edit_message.assert_awaited_once()
                client.reset_mock()
