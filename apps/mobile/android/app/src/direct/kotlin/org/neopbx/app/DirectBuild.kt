package org.neopbx.app

import android.content.Context
import io.flutter.plugin.common.BinaryMessenger

/** What only the APK we release ourselves can do: update itself, and stay connected without push. */
object DirectBuild {
    fun attach(context: Context, messenger: BinaryMessenger) {
        AppUpdates.attach(context, messenger)
        StayConnected.attach(context, messenger)
    }
}
