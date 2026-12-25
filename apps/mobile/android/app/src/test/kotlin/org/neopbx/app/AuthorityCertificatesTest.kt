package org.neopbx.app

import java.io.File
import java.nio.file.Files
import java.util.Date
import org.junit.AfterClass
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class AuthorityCertificatesTest {
    @Test
    fun takesEveryAuthorityAndSaysWhatItIgnored() {
        val read = AuthorityCertificates.read("Our root:\n$root\n$server\n-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n$other")
        assertEquals(listOf(root, other).map(::plain), read.pem.map(::plain))
        assertEquals(4, read.notes.size)
        assertTrue(read.notes[0], read.notes[0].startsWith("certificate 1 trusted, valid until 20"))
        assertEquals("certificate 2 ignored: not the certificate of an authority", read.notes[1])
        assertEquals("certificate 3 ignored: not readable", read.notes[2])
        assertTrue(read.notes[3], read.notes[3].startsWith("certificate 4 trusted"))
    }

    @Test
    fun saysWhenAnAuthorityIsExpiredOrNotValidYet() {
        val day = 24L * 60 * 60 * 1000
        val now = System.currentTimeMillis()
        val expired = AuthorityCertificates.read(root, Date(now + 10 * day))
        assertTrue(expired.notes[0], expired.notes[0].startsWith("certificate 1 not trusted: expired on 20"))
        val early = AuthorityCertificates.read(root, Date(now - 10 * day))
        assertTrue(early.notes[0], early.notes[0].startsWith("certificate 1 not trusted yet: valid from 20"))
        // It counts from its day on without a new look
        assertEquals(1, early.pem.size)
    }

    // A form with one line for the value: the line breaks are gone, spaces, or written out
    @Test
    fun takesAnAuthorityWithoutItsLineBreaks() {
        for (text in listOf(root.replace("\n", ""), root.replace("\n", " "), root.replace("\n", "\\n"), root.replace("\n", "\r\n"))) {
            assertEquals(listOf(plain(root)), AuthorityCertificates.read(text).pem.map(::plain))
        }
    }

    @Test
    fun nothingEnteredIsNothingToSayAndOtherTextIs() {
        assertEquals(0, AuthorityCertificates.read(" \n").notes.size)
        val read = AuthorityCertificates.read("https://pki.example.com/root.pem")
        assertEquals(0, read.pem.size)
        assertEquals(listOf("ignored: no PEM certificate in the text"), read.notes)
    }

    companion object {
        private val dir: File = Files.createTempDirectory("neopbx-authorities").toFile()
        private val root = make("root", "CA:TRUE")
        private val other = make("other", "CA:TRUE")
        private val server = make("server", "CA:FALSE")

        private fun plain(pem: String) = pem.replace(Regex("\\s"), "")

        private fun make(name: String, constraints: String): String {
            val out = File(dir, "$name.pem")
            // The system's own file would name CA:TRUE a second time
            val config = File(dir, "$name.cnf").apply {
                writeText("[req]\ndistinguished_name=dn\nprompt=no\nx509_extensions=x\n[dn]\nCN=$name\n[x]\nbasicConstraints=critical,$constraints\n")
            }
            val made = ProcessBuilder(
                "openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "2", "-config", config.path,
                "-keyout", File(dir, "$name.key").path, "-out", out.path,
            ).redirectErrorStream(true).start()
            val said = made.inputStream.bufferedReader().readText()
            check(made.waitFor() == 0) { said }
            return out.readText()
        }

        @AfterClass
        @JvmStatic
        fun clean() {
            dir.deleteRecursively()
        }
    }
}
