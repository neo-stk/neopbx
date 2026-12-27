package org.neopbx.app

import android.content.Context
import io.flutter.plugin.common.BinaryMessenger

/** A build for a store: the store updates the app, and it needs push to ring (src/direct has the other one). */
object DirectBuild {
    fun attach(context: Context, messenger: BinaryMessenger) = Unit
}
