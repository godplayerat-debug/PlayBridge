package ir.playbridge

import java.io.DataInputStream
import java.io.OutputStream
import java.nio.ByteBuffer

/** Same wire protocol as the Windows host (host/proto.go). */
object Proto {
    const val TCP_PORT = 47800
    const val UDP_PORT = 47801
    const val VERSION = 1
    const val VIDEO: Int = 1
    const val PING: Int = 2
    const val INPUT: Int = 10
    const val KEYFRAME: Int = 11
    const val PONG: Int = 12

    const val IN_ABS = 1; const val IN_BUTTON = 2; const val IN_SCROLL = 3
    const val IN_KEY = 4; const val IN_TEXT = 5; const val IN_REL = 6
    const val IN_TOUCH = 7; const val IN_NAV = 8 // game mode: Android multi-touch and Android keys

    fun readLine(i: DataInputStream): String {
        val sb = StringBuilder()
        while (true) {
            val b = i.read()
            if (b < 0) throw java.io.EOFException()
            if (b == '\n'.code) break
            sb.append(b.toChar())
            if (sb.length > 4096) throw java.io.IOException("line too long")
        }
        return String(sb.toString().toByteArray(Charsets.ISO_8859_1), Charsets.UTF_8)
    }

    fun write(o: OutputStream, type: Int, p: ByteArray) {
        val h = ByteBuffer.allocate(5).put(type.toByte()).putInt(p.size).array()
        synchronized(o) { o.write(h); o.write(p); o.flush() }
    }

    fun abs(x: Int, y: Int) = ByteBuffer.allocate(5).put(IN_ABS.toByte()).putShort(x.toShort()).putShort(y.toShort()).array()
    fun button(b: Int, down: Boolean, x: Int, y: Int) = ByteBuffer.allocate(7).put(IN_BUTTON.toByte())
        .put(b.toByte()).put((if (down) 1 else 0).toByte()).putShort(x.toShort()).putShort(y.toShort()).array()
    fun scroll(dy: Int, dx: Int) = ByteBuffer.allocate(5).put(IN_SCROLL.toByte()).putShort(dy.toShort()).putShort(dx.toShort()).array()
    fun key(vk: Int, down: Boolean) = ByteBuffer.allocate(4).put(IN_KEY.toByte()).putShort(vk.toShort()).put((if (down) 1 else 0).toByte()).array()
    fun text(s: String) = byteArrayOf(IN_TEXT.toByte()) + s.toByteArray(Charsets.UTF_8)
    /** action: 0 down, 1 up, 2 move, 3 cancel; x, y: 0..65535 across the game screen */
    fun touch(action: Int, id: Int, x: Int, y: Int) = ByteBuffer.allocate(7).put(IN_TOUCH.toByte()).put(action.toByte())
        .put(id.toByte()).putShort(x.toShort()).putShort(y.toShort()).array()
    fun nav(keycode: Int) = ByteBuffer.allocate(3).put(IN_NAV.toByte()).putShort(keycode.toShort()).array()
    fun rel(dx: Int, dy: Int) = ByteBuffer.allocate(5).put(IN_REL.toByte()).putShort(dx.toShort()).putShort(dy.toShort()).array()
}
