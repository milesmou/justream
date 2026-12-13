package dev.margbug.mydouyin.tv.ui

import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.FilterGroup
import dev.margbug.mydouyin.tv.core.FilterOption
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.Shelf
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test

class TvboxDiscoverTest {
    private val home = Shelf("home", "片源推荐", hasMore = true, cursor = "home")
    private val movies = Shelf("disc-movie_hot", "热门电影", hasMore = true, cursor = "disc:movie_hot:1")
    private val initial = FeedState(Load.Ready(FeedPage(shelves = listOf(home, movies))))
    private val card = MediaCard(Mode.TVBOX, "movie")
    private val first = FeedPage(items = listOf(card), hasMore = true, nextCursor = "disc:movie_hot:2")

    @Test
    fun switchingSiteClearsFiltersAndPaginationUsesTheActualWinner() {
        val group = FilterGroup("site", "站点", listOf(FilterOption("fast", "快站")))
        val state = FeedState(Load.Ready(FeedPage(filters = listOf(group))), mapOf("site" to "bad", "type" to "3"))
        assertEquals(mapOf("site" to "fast", "type" to "3"), state.libraryFilter())
        assertEquals(mapOf("site" to "fast", "type" to "5"), state.libraryFilter("type", "5"))
        assertEquals(mapOf("site" to "other"), state.libraryFilter("site", "other"))
    }

    @Test
    fun slowHomeDoesNotBlockMoviesOrOverwriteTheirNextPage() {
        val pending = initial.beginShelf(home)!!.beginShelf(movies)!!
        assertNull(pending.beginShelf(movies))
        val ready = pending.finishShelf(movies, first)
        val row = ready.load.valueOrNull!!.shelves.last()
        assertEquals(first.items, row.items)
        assertEquals(first.nextCursor, row.cursor)
        val site = Shelf("home", "站点 · 推荐", items = listOf(MediaCard(Mode.TVBOX, "site")))
        val second = FeedPage(items = listOf(card, card.copy(id = "second")))
        val done = ready.beginShelf(row)!!.finishShelf(home, FeedPage(shelves = listOf(site))).finishShelf(row, second)
        assertEquals(listOf(site, movies.copy(items = second.items, cursor = "", hasMore = false)), done.load.valueOrNull!!.shelves)
        assertNull(done.beginShelf(done.load.valueOrNull!!.shelves.last()))
    }

    @Test
    fun retryIsIsolatedAndOldResultsCannotReplaceRefreshedRows() {
        val failed = initial.beginShelf(movies)!!.finishShelf(movies, null)
        assertEquals(setOf(movies.id), failed.failedShelves)
        val retry = failed.beginShelf(movies)!!
        assertEquals(setOf(movies.id), retry.failedShelves)
        assertNull(retry.beginShelf(movies))
        assertSame(retry, retry.finishShelf(movies.copy(), first))
        val ready = retry.finishShelf(movies, first)
        assertEquals(emptySet<String>(), ready.failedShelves)
        assertEquals(first.items, ready.load.valueOrNull!!.shelves.last().items)
    }
}
