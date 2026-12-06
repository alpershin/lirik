package io.github.zcag.lirik

import java.time.OffsetDateTime

fun epochMillis(s: String) = runCatching { OffsetDateTime.parse(s).toInstant().toEpochMilli() }.getOrDefault(0L)
