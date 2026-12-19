package dev.margbug.mydouyin.tv

import android.content.Context
import android.content.pm.ActivityInfo
import android.content.pm.PackageManager
import android.view.InputDevice
import android.view.KeyEvent
import android.view.MotionEvent
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.DeviceUiMode
import dev.margbug.mydouyin.tv.ui.PREF_DEVICE_UI_MODE
import dev.margbug.mydouyin.tv.ui.PREF_TOUCH_ORIENTATION
import dev.margbug.mydouyin.tv.ui.TouchScreenOrientation
import dev.margbug.mydouyin.tv.ui.loadDeviceUiMode
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows
import org.robolectric.annotation.Config

/** Explicit UI modes make TV and touch layouts testable on either emulator form factor. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [26], qualifiers = "w412dp-h915dp-port-xhdpi")
class DeviceUiModeTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun explicitModesOverrideAutomaticDetection() {
        assertTrue(DeviceUiMode.AUTO.isTv(true))
        assertFalse(DeviceUiMode.AUTO.isTv(false))
        assertTrue(DeviceUiMode.TV.isTv(false))
        assertFalse(DeviceUiMode.MOBILE.isTv(true))
        assertEquals(DeviceUiMode.TV, DeviceUiMode.next(DeviceUiMode.AUTO))
        assertEquals(DeviceUiMode.MOBILE, DeviceUiMode.next(DeviceUiMode.TV))
        assertEquals(DeviceUiMode.AUTO, DeviceUiMode.next(DeviceUiMode.MOBILE))

        val preferences = RuntimeEnvironment.getApplication()
            .getSharedPreferences("device-ui-mode-test", Context.MODE_PRIVATE)
        preferences.edit().clear().putString(PREF_DEVICE_UI_MODE, DeviceUiMode.TV.id).commit()
        assertEquals(DeviceUiMode.TV, loadDeviceUiMode(preferences))
        preferences.edit().putString(PREF_DEVICE_UI_MODE, "unknown").commit()
        assertEquals(DeviceUiMode.AUTO, loadDeviceUiMode(preferences))
    }

    @Test
    fun forcedTvKeepsLandscapeOnTouchEmulatorAndChangesImmediately() {
        setDeviceFeatures(touchscreen = true, leanback = false)
        val controller = Robolectric.buildActivity(MainActivity::class.java).setup()
        val activity = controller.get()
        val vm = activity.vm()
        try {
            composeRule.runOnIdle {
                vm.chooseTouchOrientation(TouchScreenOrientation.PORTRAIT)
                vm.chooseDeviceUiMode(DeviceUiMode.TV)
            }
            composeRule.waitForIdle()
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_LANDSCAPE, activity.requestedOrientation)

            activity.pressScreen(InputDevice.SOURCE_TOUCHSCREEN)
            composeRule.waitForIdle()
            assertEquals(
                "a touch on a touch-enabled TV emulator must not undo the explicit TV mode",
                ActivityInfo.SCREEN_ORIENTATION_LANDSCAPE,
                activity.requestedOrientation,
            )

            composeRule.runOnIdle { vm.chooseDeviceUiMode(DeviceUiMode.MOBILE) }
            composeRule.waitForIdle()
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT, activity.requestedOrientation)

            composeRule.runOnIdle { vm.chooseDeviceUiMode(DeviceUiMode.TV) }
            composeRule.waitForIdle()
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_LANDSCAPE, activity.requestedOrientation)
        } finally {
            composeRule.runOnIdle {
                vm.chooseTouchOrientation(TouchScreenOrientation.AUTO)
                vm.chooseDeviceUiMode(DeviceUiMode.AUTO)
            }
            controller.pause().stop().destroy()
            clearLocalUiPreferences(activity.application)
        }
    }

    @Test
    fun forcedMobileOnTvEmulatorIgnoresDpadUntilAutoIsRestored() {
        setDeviceFeatures(touchscreen = false, leanback = true)
        val controller = Robolectric.buildActivity(MainActivity::class.java).setup()
        val activity = controller.get()
        val vm = activity.vm()
        try {
            composeRule.runOnIdle {
                vm.chooseTouchOrientation(TouchScreenOrientation.PORTRAIT)
                vm.chooseDeviceUiMode(DeviceUiMode.MOBILE)
            }
            composeRule.waitForIdle()
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT, activity.requestedOrientation)

            activity.dispatchKeyEvent(KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_DPAD_DOWN))
            activity.dispatchKeyEvent(KeyEvent(KeyEvent.ACTION_UP, KeyEvent.KEYCODE_DPAD_DOWN))
            composeRule.waitForIdle()
            assertEquals(
                "a D-pad key must not promote the explicit mobile layout to TV",
                ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT,
                activity.requestedOrientation,
            )

            composeRule.runOnIdle { vm.chooseDeviceUiMode(DeviceUiMode.AUTO) }
            composeRule.waitForIdle()
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_LANDSCAPE, activity.requestedOrientation)
        } finally {
            composeRule.runOnIdle {
                vm.chooseTouchOrientation(TouchScreenOrientation.AUTO)
                vm.chooseDeviceUiMode(DeviceUiMode.AUTO)
            }
            controller.pause().stop().destroy()
            clearLocalUiPreferences(activity.application)
        }
    }

    private fun clearLocalUiPreferences(context: Context) {
        context.getSharedPreferences("browsing", Context.MODE_PRIVATE)
            .edit()
            .remove(PREF_DEVICE_UI_MODE)
            .remove(PREF_TOUCH_ORIENTATION)
            .commit()
    }

    private fun setDeviceFeatures(touchscreen: Boolean, leanback: Boolean) {
        val manager = Shadows.shadowOf(RuntimeEnvironment.getApplication().packageManager)
        manager.setSystemFeature(PackageManager.FEATURE_TOUCHSCREEN, touchscreen)
        manager.setSystemFeature(PackageManager.FEATURE_LEANBACK, leanback)
        @Suppress("DEPRECATION")
        manager.setSystemFeature(PackageManager.FEATURE_TELEVISION, false)
    }

    private fun MainActivity.vm(): AppViewModel =
        MainActivity::class.java.getDeclaredMethod("getVm").apply { isAccessible = true }
            .invoke(this) as AppViewModel

    private fun MainActivity.pressScreen(source: Int) {
        for (action in listOf(MotionEvent.ACTION_DOWN, MotionEvent.ACTION_UP)) {
            val event = MotionEvent.obtain(0, 1, action, 50f, 50f, 0)
            event.source = source
            dispatchTouchEvent(event)
            event.recycle()
        }
    }
}
