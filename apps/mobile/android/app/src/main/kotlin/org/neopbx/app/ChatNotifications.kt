package org.neopbx.app

import android.Manifest
import android.app.Activity
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Person
import android.app.RemoteInput
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.drawable.Icon
import android.os.Build
import android.os.Handler
import android.os.Looper
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodChannel
import java.util.UUID
import org.json.JSONObject

/**
 * The channel org.neopbx.app/chat_notifications: local notifications with
 * inline reply (RemoteInput) and tap-to-open for background messages and push wakes.
 */
class ChatNotifications(context: Context) {
    private val appContext: Context = context.applicationContext
    private var currentActivity: Activity? = null
    private var channel: MethodChannel? = null

    fun bindActivity(activity: Activity) {
        currentActivity = activity
        channel?.let { drainPending(it) }
    }

    fun unbindActivity(activity: Activity) {
        if (currentActivity === activity) {
            currentActivity = null
        }
    }

    fun attach(messenger: BinaryMessenger) {
        val ch = MethodChannel(messenger, CHANNEL)
        channel = ch
        activeChannel = ch

        ch.setMethodCallHandler { call, result ->
            when (call.method) {
                "initialize" -> {
                    val channelName = call.argument<String>("channelName") ?: "Chat messages"
                    ensureChannel(appContext, channelName)
                    val act = currentActivity
                    if (act != null &&
                        Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
                        appContext.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) !=
                        PackageManager.PERMISSION_GRANTED
                    ) {
                        act.requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), REQ_NOTIFICATIONS)
                    }
                    drainPending(ch)
                    result.success(null)
                }

                "showMessage" -> {
                    val systemId = call.argument<String>("systemId") ?: ""
                    val conversationId = call.argument<String>("conversationId") ?: ""
                    val title = call.argument<String>("title") ?: ""
                    val body = call.argument<String>("body") ?: ""
                    val senderName = call.argument<String>("senderName") ?: title
                    val replyLabel = call.argument<String>("replyLabel") ?: "Reply"
                    val replyHint = call.argument<String>("replyHint") ?: "Write a reply"
                    val readLabel = call.argument<String>("readLabel") ?: ""
                    val channelName = call.argument<String>("channelName") ?: "Chat messages"
                    val publicBody = call.argument<String>("publicBody") ?: "New message"
                    val hidePreview = call.argument<Boolean>("hidePreview") ?: false
                    val canReply = call.argument<Boolean>("canReply") ?: true
                    if (systemId.isNotEmpty() && conversationId.isNotEmpty()) {
                        showNotification(
                            context = appContext,
                            systemId = systemId,
                            conversationId = conversationId,
                            title = title,
                            body = body,
                            senderName = senderName,
                            replyLabel = replyLabel,
                            replyHint = replyHint,
                            readLabel = readLabel,
                            channelName = channelName,
                            publicBody = publicBody,
                            hidePreview = hidePreview,
                            canReply = canReply,
                        )
                    }
                    result.success(null)
                }

                "showProgress" -> {
                    val systemId = call.argument<String>("systemId") ?: ""
                    val conversationId = call.argument<String>("conversationId") ?: ""
                    if (systemId.isNotEmpty() && conversationId.isNotEmpty()) {
                        showProgress(
                            context = appContext,
                            systemId = systemId,
                            conversationId = conversationId,
                            openConversationId = call.argument<String>("openConversationId") ?: conversationId,
                            title = call.argument<String>("title") ?: "",
                            body = call.argument<String>("body") ?: "",
                            publicBody = call.argument<String>("publicBody") ?: "NeoPBX",
                            progress = call.argument<Int>("progress") ?: -1,
                            timeoutMs = call.argument<Number>("timeoutMs")?.toLong() ?: 0L,
                        )
                    }
                    result.success(null)
                }

                "cancelConversation" -> {
                    val systemId = call.argument<String>("systemId") ?: ""
                    val conversationId = call.argument<String>("conversationId") ?: ""
                    if (systemId.isNotEmpty() && conversationId.isNotEmpty()) {
                        cancelConversation(appContext, systemId, conversationId)
                    }
                    result.success(null)
                }

                "cancelSystem" -> {
                    val systemId = call.argument<String>("systemId") ?: ""
                    if (systemId.isNotEmpty()) {
                        cancelSystem(appContext, systemId)
                    }
                    result.success(null)
                }

                "keptActions" -> result.success(keptActions(appContext))

                "actionDone" -> {
                    call.argument<String>("id")?.let { actionDone(appContext, it) }
                    result.success(null)
                }

                else -> result.notImplemented()
            }
        }
        drainPending(ch)
    }

    fun handleIntent(intent: Intent?) {
        if (intent == null) return
        val systemId = intent.getStringExtra(EXTRA_SYSTEM_ID) ?: return
        val conversationId = intent.getStringExtra(EXTRA_CONVERSATION_ID) ?: return
        if (systemId.isEmpty() || conversationId.isEmpty()) return
        intent.removeExtra(EXTRA_SYSTEM_ID)
        intent.removeExtra(EXTRA_CONVERSATION_ID)
        deliverOpen(systemId, conversationId)
    }

    companion object {
        private const val CHANNEL = "org.neopbx.app/chat_notifications"
        private const val NOTIF_CHANNEL_ID = "neopbx_chat"
        private const val PROGRESS_CHANNEL_ID = "neopbx_fax_progress"
        private const val REQ_NOTIFICATIONS = 4105
        const val ACTION_CHAT_REPLY = "org.neopbx.app.ACTION_CHAT_REPLY"
        const val ACTION_CHAT_READ = "org.neopbx.app.ACTION_CHAT_READ"
        const val EXTRA_SYSTEM_ID = "neopbx_chat_system_id"
        const val EXTRA_CONVERSATION_ID = "neopbx_chat_conversation_id"
        const val KEY_REPLY_TEXT = "neopbx_chat_reply_text"

        @Volatile
        private var activeChannel: MethodChannel? = null
        private val pendingActions = mutableListOf<Pair<String, Map<String, String>>>()

        /** Replies and read marks from notifications, by id, until the app has dealt with them. */
        private const val KEPT_ACTIONS = "chat_notification_actions"

        /** The broadcasts of kept actions, held open so that Android leaves the process running. */
        private val openBroadcasts = mutableMapOf<String, BroadcastReceiver.PendingResult>()
        private const val BROADCAST_MS = 9_000L

        private fun notificationId(systemId: String, conversationId: String): Int =
            "$systemId:$conversationId".hashCode()

        private fun notificationTag(systemId: String): String = "chat:$systemId"

        private fun ensureChannel(context: Context, name: String) {
            val manager = context.getSystemService(NotificationManager::class.java) ?: return
            val channel = NotificationChannel(NOTIF_CHANNEL_ID, name, NotificationManager.IMPORTANCE_HIGH)
            manager.createNotificationChannel(channel)
        }

        private fun showNotification(
            context: Context,
            systemId: String,
            conversationId: String,
            title: String,
            body: String,
            senderName: String,
            replyLabel: String,
            replyHint: String,
            readLabel: String = "",
            channelName: String,
            publicBody: String,
            hidePreview: Boolean,
            canReply: Boolean = true,
        ) {
            ensureChannel(context, channelName)
            val manager = context.getSystemService(NotificationManager::class.java) ?: return
            val id = notificationId(systemId, conversationId)

            val openIntent = Intent(context, MainActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
                putExtra(EXTRA_SYSTEM_ID, systemId)
                putExtra(EXTRA_CONVERSATION_ID, conversationId)
            }
            val openFlags = PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            val contentPending = PendingIntent.getActivity(context, id, openIntent, openFlags)

            val publicNotification = Notification.Builder(context, NOTIF_CHANNEL_ID)
                .setSmallIcon(R.drawable.ic_stat_neopbx)
                .setColor(context.getColor(R.color.neopbx_notification_accent))
                .setContentTitle("NeoPBX")
                .setContentText(publicBody)
                .setCategory(Notification.CATEGORY_MESSAGE)
                .setNumber(AppBadge.count(context))
                .setVisibility(Notification.VISIBILITY_PUBLIC)
                .setAutoCancel(true)
                .setContentIntent(contentPending)
                .build()

            val notification = if (hidePreview || !canReply) {
                val text = if (hidePreview) publicBody else body
                Notification.Builder(context, NOTIF_CHANNEL_ID)
                    .setSmallIcon(R.drawable.ic_stat_neopbx)
                    .setColor(context.getColor(R.color.neopbx_notification_accent))
                    .setContentTitle(if (hidePreview) "NeoPBX" else title)
                    .setContentText(text)
                    .setStyle(Notification.BigTextStyle().bigText(text))
                    .setCategory(Notification.CATEGORY_MESSAGE)
                    .setNumber(AppBadge.count(context))
                    .setVisibility(Notification.VISIBILITY_PRIVATE)
                    .setPublicVersion(publicNotification)
                    .setAutoCancel(true)
                    .setContentIntent(contentPending)
                    .build()
            } else {
                val replyIntent = Intent(context, ChatNotificationReplyReceiver::class.java).apply {
                    action = ACTION_CHAT_REPLY
                    putExtra(EXTRA_SYSTEM_ID, systemId)
                    putExtra(EXTRA_CONVERSATION_ID, conversationId)
                }
                val replyFlags = PendingIntent.FLAG_UPDATE_CURRENT or
                    (if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) PendingIntent.FLAG_MUTABLE else 0)
                val replyPending = PendingIntent.getBroadcast(context, id xor 0x55aa, replyIntent, replyFlags)

                val remoteInput = RemoteInput.Builder(KEY_REPLY_TEXT).setLabel(replyHint).build()
                // Android Auto reads the message aloud and sends the spoken answer through this
                // action: it must say it replies, have one RemoteInput and show no screen.
                val replyAction = Notification.Action.Builder(null as Icon?, replyLabel, replyPending)
                    .addRemoteInput(remoteInput)
                    .setAllowGeneratedReplies(false)
                    .setSemanticAction(Notification.Action.SEMANTIC_ACTION_REPLY)
                    .addExtras(noScreenExtras())
                    .build()
                val readAction = if (readLabel.isBlank()) null else {
                    val readIntent = Intent(context, ChatNotificationReplyReceiver::class.java).apply {
                        action = ACTION_CHAT_READ
                        putExtra(EXTRA_SYSTEM_ID, systemId)
                        putExtra(EXTRA_CONVERSATION_ID, conversationId)
                    }
                    val readPending = PendingIntent.getBroadcast(
                        context,
                        id xor 0x2bd1,
                        readIntent,
                        PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
                    )
                    Notification.Action.Builder(null as Icon?, readLabel, readPending)
                        .setSemanticAction(Notification.Action.SEMANTIC_ACTION_MARK_AS_READ)
                        .addExtras(noScreenExtras())
                        .build()
                }

                val sender = Person.Builder().setName(senderName.ifEmpty { title }).build()
                val style = Notification.MessagingStyle(sender)
                    .setConversationTitle(if (title != senderName) title else null)
                    .addMessage(body, System.currentTimeMillis(), sender)

                Notification.Builder(context, NOTIF_CHANNEL_ID)
                    .setSmallIcon(R.drawable.ic_stat_neopbx)
                    .setColor(context.getColor(R.color.neopbx_notification_accent))
                    .setContentTitle(title)
                    .setContentText(body)
                    .setStyle(style)
                    .setCategory(Notification.CATEGORY_MESSAGE)
                    .setNumber(AppBadge.count(context))
                    .setVisibility(Notification.VISIBILITY_PRIVATE)
                    .setPublicVersion(publicNotification)
                    .setAutoCancel(true)
                    .setContentIntent(contentPending)
                    .addAction(replyAction)
                    .apply { if (readAction != null) addAction(readAction) }
                    .build()
            }

            manager.notify(notificationTag(systemId), id, notification)
        }

        /**
         * How far a fax is, with the system's progress bar: silent, updated in place, and gone by
         * itself after timeoutMs when the app was stopped before the fax ended. progress is 0 to
         * 100, or -1 while nothing moves (the fax waits for its next try).
         */
        private fun showProgress(
            context: Context,
            systemId: String,
            conversationId: String,
            openConversationId: String,
            title: String,
            body: String,
            publicBody: String,
            progress: Int,
            timeoutMs: Long,
        ) {
            val manager = context.getSystemService(NotificationManager::class.java) ?: return
            manager.createNotificationChannel(
                NotificationChannel(PROGRESS_CHANNEL_ID, publicBody, NotificationManager.IMPORTANCE_LOW),
            )
            val id = notificationId(systemId, conversationId)
            val openIntent = Intent(context, MainActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
                putExtra(EXTRA_SYSTEM_ID, systemId)
                putExtra(EXTRA_CONVERSATION_ID, openConversationId)
            }
            val open = PendingIntent.getActivity(
                context,
                id,
                openIntent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )

            fun builder(heading: String, text: String): Notification.Builder =
                Notification.Builder(context, PROGRESS_CHANNEL_ID)
                    .setSmallIcon(R.drawable.ic_stat_neopbx)
                    .setColor(context.getColor(R.color.neopbx_notification_accent))
                    .setContentTitle(heading)
                    .setContentText(text)
                    .setCategory(Notification.CATEGORY_PROGRESS)
                    .setOnlyAlertOnce(true)
                    .setOngoing(true)
                    .setContentIntent(open)
                    .apply { if (progress >= 0) setProgress(100, progress.coerceAtMost(100), false) }

            // The locked screen says only that a fax is on its way, not to whom
            val notification = builder(title, body)
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setPublicVersion(builder("NeoPBX", publicBody).build())
                .apply { if (timeoutMs > 0) setTimeoutAfter(timeoutMs) }
                .build()
            manager.notify(notificationTag(systemId), id, notification)
        }

        fun cancelConversation(context: Context, systemId: String, conversationId: String) {
            val manager = context.getSystemService(NotificationManager::class.java) ?: return
            manager.cancel(notificationTag(systemId), notificationId(systemId, conversationId))
        }

        fun cancelSystem(context: Context, systemId: String) {
            val manager = context.getSystemService(NotificationManager::class.java) ?: return
            val tag = notificationTag(systemId)
            for (active in manager.activeNotifications) {
                if (active.tag == tag) {
                    manager.cancel(active.tag, active.id)
                }
            }
            for (action in keptActions(context)) {
                if (action["systemId"] == systemId) action["id"]?.let { actionDone(context, it) }
            }
        }

        fun deliverOpen(systemId: String, conversationId: String) {
            dispatch("onNotificationOpen", mapOf("systemId" to systemId, "conversationId" to conversationId))
        }

        /**
         * Marks an action as one that shows no screen. The platform builder has no setter for
         * it; AndroidX's NotificationCompat, which Android Auto reads actions with, takes it
         * from this extra.
         */
        private fun noScreenExtras(): android.os.Bundle = android.os.Bundle().apply {
            putBoolean("android.support.action.showsUserInterface", false)
        }

        /**
         * Keeps a reply or a read mark on the phone and has the app deal with it, also when it is
         * closed: the engine starts without a screen and asks for what is kept.
         */
        fun keepAction(context: Context, broadcast: BroadcastReceiver.PendingResult, action: Map<String, String>) {
            // By time first: they are handed over in the order of their ids
            val id = "nr-${System.currentTimeMillis()}-${UUID.randomUUID().toString().take(8)}"
            context.getSharedPreferences(KEPT_ACTIONS, Context.MODE_PRIVATE)
                .edit().putString(id, JSONObject(action).toString()).commit()
            openBroadcasts[id] = broadcast
            Handler(Looper.getMainLooper()).postDelayed({ openBroadcasts.remove(id)?.finish() }, BROADCAST_MS)
            MainActivity.startEngineInBackground(context)
            activeChannel?.invokeMethod("onActionKept", null)
        }

        private fun keptActions(context: Context): List<Map<String, String>> =
            context.getSharedPreferences(KEPT_ACTIONS, Context.MODE_PRIVATE).all.toSortedMap().map { (id, kept) ->
                val action = JSONObject(kept as String)
                action.keys().asSequence().associateWith { action.getString(it) } + ("id" to id)
            }

        private fun actionDone(context: Context, id: String) {
            context.getSharedPreferences(KEPT_ACTIONS, Context.MODE_PRIVATE).edit().remove(id).apply()
            openBroadcasts.remove(id)?.finish()
        }

        private fun dispatch(method: String, args: Map<String, String>) {
            val ch = activeChannel
            if (ch != null) {
                ch.invokeMethod(method, args)
            } else {
                synchronized(pendingActions) {
                    pendingActions.add(method to args)
                }
            }
        }

        private fun drainPending(ch: MethodChannel) {
            val items = synchronized(pendingActions) {
                val copy = pendingActions.toList()
                pendingActions.clear()
                copy
            }
            for ((method, args) in items) {
                ch.invokeMethod(method, args)
            }
        }
    }
}

class ChatNotificationReplyReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val systemId = intent.getStringExtra(ChatNotifications.EXTRA_SYSTEM_ID) ?: return
        val conversationId = intent.getStringExtra(ChatNotifications.EXTRA_CONVERSATION_ID) ?: return
        if (intent.action == ChatNotifications.ACTION_CHAT_READ) {
            ChatNotifications.cancelConversation(context, systemId, conversationId)
            ChatNotifications.keepAction(
                context,
                goAsync(),
                mapOf(
                    "method" to "onNotificationRead",
                    "systemId" to systemId,
                    "conversationId" to conversationId,
                ),
            )
            return
        }
        if (intent.action != ChatNotifications.ACTION_CHAT_REPLY) return
        val results = RemoteInput.getResultsFromIntent(intent) ?: return
        val replyText = results.getCharSequence(ChatNotifications.KEY_REPLY_TEXT)?.toString()?.trim() ?: return
        if (replyText.isEmpty()) return
        ChatNotifications.cancelConversation(context, systemId, conversationId)
        ChatNotifications.keepAction(
            context,
            goAsync(),
            mapOf(
                "method" to "onNotificationReply",
                "systemId" to systemId,
                "conversationId" to conversationId,
                "replyText" to replyText,
            ),
        )
    }
}
