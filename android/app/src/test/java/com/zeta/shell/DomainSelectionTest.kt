package com.zeta.shell

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class DomainSelectionTest {
    @Test fun nextSkipsCurrentAndWraps() {
        val domains = listOf("https://a.example", "https://b.example")
        assertEquals("https://b.example", DomainSelection.next(domains, "https://a.example"))
        assertEquals("https://a.example", DomainSelection.next(domains, "https://b.example"))
        assertEquals("https://a.example", DomainSelection.next(domains, null))
        assertNull(DomainSelection.next(emptyList(), null))
    }

    @Test fun withPathKeepsPathAndQuery() {
        assertEquals(
            "https://b.example/orders/7?tab=items",
            DomainSelection.withPath("https://b.example", "https://a.example/orders/7?tab=items"),
        )
        assertEquals("https://b.example", DomainSelection.withPath("https://b.example", "https://a.example/"))
        assertEquals("https://b.example", DomainSelection.withPath("https://b.example", null))
        assertEquals("https://b.example", DomainSelection.withPath("https://b.example", "not a url"))
    }

    @Test fun originOfDropsPathAndKeepsPort() {
        assertEquals("https://a.example", DomainSelection.originOf("https://a.example/x?y=1"))
        assertEquals("https://a.example:8443", DomainSelection.originOf("https://a.example:8443/x"))
        assertNull(DomainSelection.originOf("not a url"))
    }
}
