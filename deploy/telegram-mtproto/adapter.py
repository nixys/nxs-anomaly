"""Receive Anomaly ChatOps events on one bot-scoped Telethon session."""

import asyncio
import base64
import fcntl
import hashlib
import json
import logging
import os
import signal
import sqlite3
from pathlib import Path
from urllib.error import HTTPError
from urllib.request import ProxyHandler, Request, build_opener

from telethon import Button, TelegramClient, errors, events, functions, types

from mtproxy_transport import TelethonFakeTLSConnection, decode_faketls_secret

log = logging.getLogger("anomaly.telegram")


def api_request(path, data=None):
    request = Request(os.environ["ADAPTER_API"] + path, data=data, headers={
        "Content-Type": "application/json",
        "Authorization": "Bearer " + os.environ["NXS_ANOMALY_TELEGRAM_ADAPTER_SECRET"],
    })
    # The internal Service is reached directly, including in proxy-enabled pods.
    with build_opener(ProxyHandler({})).open(request, timeout=40 if data else 5) as response:
        if data:
            return json.load(response)


def keyboard(action):
    if "reply_markup" not in action:
        return None
    rows = action["reply_markup"]["inline_keyboard"]
    if not rows:
        return types.ReplyInlineMarkup([])
    return [[Button.url(b["text"], b["url"]) if "url" in b else
             Button.inline(b["text"], b["callback_data"].encode()) for b in row] for row in rows]


def envelope(event, bot_id, callback):
    if not event.chat_id or not event.sender_id or event.sender_id <= 0:
        return
    chat_type = "private" if event.is_private else "group"
    if event.is_channel:
        chat_type = "channel" if event.is_group is False else "supergroup"
    sender = event.sender
    data = dict(kind="callback" if callback else "message", bot_id=str(bot_id),
                user_id=str(event.sender_id), username=getattr(sender, "username", None) or "",
                chat_type=chat_type, chat_id=str(event.chat_id))
    if callback:
        data.update(query_id=str(event.id), message_id=event.message_id,
                    data=base64.b64encode(event.data or b"").decode("ascii"), text="")
    elif event.raw_text:
        data.update(message_id=event.id, text=event.raw_text)
    else:
        return
    return data


async def load_card(client, callback, event):
    try:
        if callback:
            return await callback.get_message()
        return await client.get_messages(int(event["chat_id"]), ids=event["message_id"])
    except (errors.RPCError, ValueError, OSError):
        return None


def event_key(data):
    if data["kind"] == "callback":
        return f"{data['bot_id']}/callback/{data['query_id']}"
    return f"{data['bot_id']}/message/{data['chat_id']}/{data['message_id']}"


async def deliver(client, event, result, callback, key, answer_pending=True):
    if event["kind"] == "callback" and answer_pending:
        answer = result["answer"].encode("utf-16-le")[:400].decode("utf-16-le", errors="ignore")
        try:
            if callback:
                await callback.answer(answer)
            else:
                await client(functions.messages.SetBotCallbackAnswerRequest(
                    query_id=int(event["query_id"]), cache_time=0, message=answer))
            log.info("callback_answered event=%s", key)
        except errors.QueryIdInvalidError:
            log.info("callback_expired event=%s", key)
        except Exception as exc:
            log.warning("callback_answer_failed event=%s error=%s", key, type(exc).__name__)
    action = result.get("action")
    if not action:
        return
    chat = int(event["chat_id"])
    if str(action["chat_id"]) != str(chat):
        raise ValueError("reply chat mismatch")
    options = dict(buttons=keyboard(action), parse_mode=None,
                   link_preview=not action.get("disable_web_page_preview", False))
    if action["method"] in ("editMessageText", "editMessageReplyMarkup") and action["message_id"] == event["message_id"]:
        try:
            if event["text"] and action.get("text", "").startswith(event["text"] + "\n\n✓ "):
                original = await load_card(client, callback, event)
                if original and original.raw_text == event["text"]:
                    options["formatting_entities"] = original.entities
            await client.edit_message(chat, event["message_id"], action.get("text"), **options)
        except errors.MessageNotModifiedError:
            log.info("message_already_edited event=%s", key)
            return
    elif action["method"] == "sendMessage":
        random_id = int.from_bytes(hashlib.sha256(key.encode()).digest()[:8], "little", signed=True)
        try:
            await client(functions.messages.SendMessageRequest(
                peer=await client.get_input_entity(chat), message=action["text"],
                random_id=random_id, no_webpage=not options["link_preview"],
                reply_markup=client.build_reply_markup(options["buttons"])))
        except errors.RandomIdDuplicateError:
            log.info("message_already_sent event=%s", key)
    else:
        raise ValueError("unsupported message action")
    log.info("message_delivered event=%s method=%s", key, action["method"])


def initialize_inbox(db):
    db.execute("CREATE TABLE IF NOT EXISTS events (key TEXT PRIMARY KEY, payload TEXT, result TEXT, answer_attempted INTEGER DEFAULT 0)")


async def process(client, db, pending, callbacks):
    while True:
        pending.clear()
        row = db.execute("SELECT key,payload,result,answer_attempted FROM events WHERE payload IS NOT NULL ORDER BY rowid LIMIT 1").fetchone()
        if row is None:
            await pending.wait()
            continue
        key, payload, saved_result, attempted = row
        event = json.loads(payload)
        if saved_result is None:
            if event["kind"] == "callback" and "text_loaded" not in event:
                original = await load_card(client, callbacks.get(key), event)
                if original:
                    event["text"] = original.raw_text or ""
                if not event["text"]:
                    log.info("message_unavailable event=%s", key)
                event["text_loaded"] = True
                payload = json.dumps(event)
                db.execute("UPDATE events SET payload=? WHERE key=?", (payload, key))
            try:
                result = await asyncio.to_thread(api_request, "/event", payload.encode())
            except Exception as exc:
                if isinstance(exc, HTTPError) and exc.code in (400, 413):
                    log.warning("api_event_rejected event=%s status=%s", key, exc.code)
                    db.execute("UPDATE events SET payload=NULL WHERE key=?", (key,))
                    callback = callbacks.pop(key, None)
                    if callback:
                        try:
                            await callback.answer("Invalid Telegram event")
                        except errors.RPCError:
                            log.info("callback_answer_failed event=%s", key)
                    continue
                log.warning("api_request_failed event=%s error=%s", key, type(exc).__name__)
                await asyncio.sleep(2)
                continue
            db.execute("UPDATE events SET result=? WHERE key=?", (json.dumps(result), key))
        else:
            result = json.loads(saved_result)
        db.execute("UPDATE events SET answer_attempted=1 WHERE key=?", (key,))
        try:
            await deliver(client, event, result, callbacks.get(key), key, not attempted)
        except (OSError, asyncio.TimeoutError, errors.ServerError, errors.FloodWaitError) as exc:
            log.warning("message_delivery_retry event=%s error=%s", key, type(exc).__name__)
            await asyncio.sleep(max(2, getattr(exc, "seconds", 0)))
            continue
        except Exception as exc:
            log.warning("message_delivery_failed event=%s error=%s", key, type(exc).__name__)
        db.execute("UPDATE events SET payload=NULL, result=NULL WHERE key=?", (key,))
        callbacks.pop(key, None)


async def run():
    os.umask(0o077)
    directory = Path("/session")
    lock = (directory / "receiver.lock").open("a")
    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    ready = directory / "ready"
    ready.unlink(missing_ok=True)
    env = os.environ
    token = env["TELEGRAM_BOT_TOKEN"]
    bot_id = int(token.split(":", 1)[0])
    proxy = (env["MTPROXY_HOST"], int(env["MTPROXY_PORT"]), decode_faketls_secret(env["MTPROXY_SECRET"]))
    client = TelegramClient(str(directory / f"bot-{bot_id}"), int(env["TELEGRAM_API_ID"]),
                            env["TELEGRAM_API_HASH"], connection=TelethonFakeTLSConnection,
                            proxy=proxy, receive_updates=False, sequential_updates=True, catch_up=True)
    db = sqlite3.connect(directory / f"events-{bot_id}.sqlite", isolation_level=None)
    initialize_inbox(db)
    callbacks = {}
    pending = asyncio.Event()

    async def accept(event, callback):
        data = envelope(event, bot_id, callback)
        if data:
            key = event_key(data)
            inserted = db.execute("INSERT OR IGNORE INTO events (key,payload) VALUES (?,?)",
                                  (key, json.dumps(data))).rowcount
            log.info("event_received event=%s duplicate=%s", key, not inserted)
            if inserted:
                if callback:
                    callbacks[key] = event
                pending.set()

    @client.on(events.CallbackQuery())
    async def on_callback(event):
        await accept(event, True)

    @client.on(events.NewMessage(incoming=True))
    async def on_message(event):
        await accept(event, False)

    async def heartbeat():
        while True:
            if client.is_connected():
                await asyncio.wait_for(client(functions.updates.GetStateRequest()), timeout=20)
                try:
                    await asyncio.to_thread(api_request, "/ready")
                except OSError:
                    ready.unlink(missing_ok=True)
                else:
                    ready.touch()
            else:
                ready.unlink(missing_ok=True)
            await asyncio.sleep(10)

    task = asyncio.current_task()
    asyncio.get_running_loop().add_signal_handler(signal.SIGTERM, task.cancel)
    try:
        await asyncio.to_thread(api_request, "/ready")
        await client.start(bot_token=token)
        me = await client.get_me()
        if not me.bot or me.id != bot_id:
            raise RuntimeError("session identity mismatch")
        await client.set_receive_updates(True)
        await client.catch_up()
        await asyncio.gather(process(client, db, pending, callbacks), heartbeat(), stop_on_disconnect(client))
    finally:
        ready.unlink(missing_ok=True)
        await client.disconnect()


async def stop_on_disconnect(client):
    await client.run_until_disconnected()
    raise ConnectionError("Telegram disconnected")


if __name__ == "__main__":
    logging.basicConfig(level=logging.INFO, format="%(levelname)s %(message)s")
    logging.getLogger("telethon").setLevel(logging.CRITICAL)
    logging.getLogger("tgnet").setLevel(logging.CRITICAL)
    try:
        asyncio.run(run())
    except asyncio.CancelledError:
        pass
    except Exception as exc:
        log.error("receiver_stopped error=%s", type(exc).__name__)
        raise SystemExit(1) from None
