package dev.margbug.mydouyin.tv.ui

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performTextInput
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.TapToPause
import java.io.File
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/** Phone settings keep every control in the shared categories without a duplicate advanced screen. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneSettingsPickersTest {

    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer

    @Before
    fun setUp() {
        compose.activity.application.getSharedPreferences("browsing", Context.MODE_PRIVATE).edit().clear().commit()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val body = when (request.requestUrl?.encodedPath) {
                    "/api/v1/settings" -> if (request.method == "PUT") request.body.readUtf8() else "{}"
                    "/api/v1/health" -> """{"ok":true,"version":"9.9.9"}"""
                    else -> "{}"
                }
                return MockResponse().setResponseCode(200).setBody(body)
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        compose.activity.application
            .getSharedPreferences("browsing", Context.MODE_PRIVATE)
            .edit()
            .clear()
            .commit()
        server.shutdown()
    }

    private fun verticalSettingsList() = compose.onNode(
        hasScrollToIndexAction() and SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange),
    )

    private fun exists(text: String) =
        compose.onAllNodes(hasText(text), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun tapRow(text: String) {
        verticalSettingsList().performScrollToNode(hasText(text))
        compose.onNodeWithText(text).performSemanticsAction(SemanticsActions.OnClick)
        compose.waitForIdle()
    }

    @Test
    fun generalSettingsOwnTheUniqueControlsWithoutASecondEntry() {
        val vm = openSettings()
        assertFalse(exists("更多设置"))
        assertFalse(exists("外观与体验"))
        assertFalse(exists("播放与弹幕"))

        val defaultMode = vm.settings.defaultMode
        tapRow("默认启动平台")
        awaitCondition { vm.settings.defaultMode != defaultMode }

        val scale = vm.settings.shortVideoScale
        tapRow("短视频画面缩放")
        awaitCondition { vm.settings.shortVideoScale != scale }

        val speed = vm.settings.defaultSpeed
        tapRow("默认播放倍速")
        awaitCondition { vm.settings.defaultSpeed != speed }

        val mobileHeight = vm.mobileDataMaxHeight
        tapRow("流量时清晰度")
        awaitCondition { vm.mobileDataMaxHeight != mobileHeight }

        val tapToPause = vm.settings.tapToPause
        tapRow("暂停手势")
        awaitCondition { vm.settings.tapToPause != tapToPause }
        assertTrue(vm.settings.tapToPause in TapToPause.entries)

        val background = vm.settings.backgroundPlayback
        tapRow("后台播放")
        awaitCondition { vm.settings.backgroundPlayback != background }
    }

    @Test
    fun appearanceChoosesAndPersistsTheLocalUiMode() {
        val vm = openSettings()
        val preferences = compose.activity.getSharedPreferences("browsing", Context.MODE_PRIVATE)
        assertEquals(DeviceUiMode.AUTO, vm.deviceUiMode)

        tapRow("界面模式")
        awaitCondition { vm.deviceUiMode == DeviceUiMode.TV }
        assertEquals(DeviceUiMode.TV.id, preferences.getString(PREF_DEVICE_UI_MODE, null))

        tapRow("界面模式")
        awaitCondition { vm.deviceUiMode == DeviceUiMode.MOBILE }
        assertEquals(DeviceUiMode.MOBILE.id, preferences.getString(PREF_DEVICE_UI_MODE, null))

        compose.runOnIdle { vm.chooseDeviceUiMode(DeviceUiMode.AUTO) }
    }

    @Test
    fun danmakuTabKeepsPreviewAndBlockedWords() {
        val vm = openSettings()
        compose.onNodeWithText("弹幕与字幕").performClick()
        compose.waitForIdle()

        verticalSettingsList().performScrollToNode(hasText("实时预览", substring = true))
        compose.onNodeWithText("实时预览", substring = true).assertExists()

        verticalSettingsList().performScrollToNode(hasText("弹幕屏蔽词"))
        compose.onNodeWithText("弹幕屏蔽词").assertExists()
        compose.onNode(hasSetTextAction()).performTextInput("剧透")
        compose.onNodeWithText("添加").performClick()
        awaitCondition { vm.settings.danmakuBlock == listOf("剧透") }

        compose.onNodeWithText("剧透 ×").performClick()
        awaitCondition { vm.settings.danmakuBlock.isEmpty() }
    }

    @Test
    fun platformAccountsKeepCoverSizeAndQualityChoices() {
        val vm = openSettings()
        compose.runOnIdle { vm.settingsCategory = SettingsCategory.PLATFORM_ACCOUNTS }
        compose.waitForIdle()

        val large = vm.shortCoversLarge
        tapRow("短视频封面大小")
        awaitCondition { vm.shortCoversLarge != large }

        val quality = vm.settings.preferredQuality
        tapRow("短视频偏好分辨率")
        awaitCondition { vm.settings.preferredQuality != quality }

        val hongguo = vm.settings.hongguoResolution
        tapRow("红果偏好分辨率")
        awaitCondition { vm.settings.hongguoResolution != hongguo }
    }

    @Test
    fun clearImageCacheShowsTheRealSizeAndEmptiesIt() {
        val dir = File(compose.activity.cacheDir, "covers-v2").apply { mkdirs() }
        File(dir, "a.bin").writeBytes(ByteArray(3 * 1024 * 1024))
        val vm = openSettings()
        verticalSettingsList().performScrollToNode(hasText("清理图片缓存"))
        awaitCondition { exists("3.0 MB") }

        tapRow("清理图片缓存")
        awaitCondition { exists("0 KB") && vm.toast?.message == "已清理图片缓存" }
        assertFalse(File(dir, "a.bin").exists())

        verticalSettingsList().performScrollToNode(hasText("内核桥接状态"))
        awaitCondition { exists("正常") }
    }

    @Test
    fun cacheFormatting() {
        assertEquals("0 KB", formatCacheSize(0))
        assertEquals("1 KB", formatCacheSize(10))
        assertEquals("512 KB", formatCacheSize(512 * 1024))
        assertEquals("3.0 MB", formatCacheSize(3L * 1024 * 1024))
    }

    private fun openSettings(): AppViewModel {
        val vm = createReadyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runOnIdle { vm.showPage(Page.SETTINGS) }
        compose.waitForIdle()
        assertTrue(exists("通用与播放"))
        return vm
    }

    private fun awaitCondition(ready: () -> Boolean) {
        compose.waitUntil(5_000) {
            ShadowLooper.idleMainLooper()
            ready()
        }
        compose.waitForIdle()
    }

    private fun createReadyVm(): AppViewModel {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app)
        awaitCondition { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t")))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        return vm
    }
}
