import java.util.Properties

// Only APK/AAB packaging needs a native toolchain. JVM tests remain independent.
val repo = rootProject.file("../..")
val api = if (providers.gradleProperty("api22").orNull.toBoolean()) 22 else 23
val output = layout.buildDirectory.dir("generated/tvCore")
val go = providers.environmentVariable("GO").getOrElse("go")

val buildTvCore = tasks.register<Exec>("buildTvCore") {
    group = "build"
    description = "Build and validate the arm64-v8a Go core"
    workingDir(repo)
    val windows = System.getProperty("os.name").startsWith("Windows")
    val sdk = Properties().apply {
        rootProject.file("local.properties").takeIf { it.exists() }?.inputStream()?.use { load(it) }
    }.getProperty("sdk.dir") ?: System.getenv("ANDROID_HOME") ?: System.getenv("ANDROID_SDK_ROOT")
    val ndk = System.getenv("ANDROID_NDK_HOME")?.takeIf { it.isNotBlank() }?.let { File(it) }
        ?: sdk?.let { File(it, "ndk").listFiles() }?.filter { it.resolve("source.properties").isFile }
            ?.maxByOrNull { it.name.split('.').joinToString(".") { v -> v.padStart(10, '0') } }
        ?: error("Android NDK missing. Install the side-by-side NDK or set ANDROID_NDK_HOME.")
    val host = when {
        windows -> "windows-x86_64"
        System.getProperty("os.name").startsWith("Mac") -> "darwin-x86_64"
        else -> "linux-x86_64"
    }
    val bin = ndk.resolve("toolchains/llvm/prebuilt/$host/bin")
    val cc = bin.resolve("aarch64-linux-android$api-clang" + if (windows) ".cmd" else "")
    val readelf = bin.resolve(if (windows) "llvm-readelf.exe" else "llvm-readelf")
    val library = output.get().file("arm64-v8a/libmydouyin_core.so").asFile

    inputs.files(fileTree(repo) {
        include("go.mod", "go.sum", "cmd/tvcore/**", "internal/**")
        exclude("**/*_test.go", "**/testdata/**", "internal/app/**")
    })
    inputs.files(cc, readelf, ndk.resolve("source.properties"), file("go-core.gradle.kts"))
    inputs.property("api", api)
    inputs.property("toolchain", providers.exec {
        workingDir(repo)
        commandLine(go, "env", "GOVERSION", "GOFLAGS", "GOEXPERIMENT")
    }.standardOutput.asText)
    outputs.file(library)

    val flags = "-Wl,-z,max-page-size=16384" + if (api >= 23) ",--pack-dyn-relocs=android" else ""
    environment("GOOS", "android")
    environment("GOARCH", "arm64")
    environment("CGO_ENABLED", "1")
    environment("CC", if (' ' in cc.path) "\"${cc.path}\"" else cc.path)
    commandLine(go, "build", "-trimpath", "-buildmode=c-shared",
        "-ldflags", "-s -w -extldflags=$flags", "-o", library, "./cmd/tvcore")
    doFirst { library.parentFile.mkdirs() }
    doLast {
        library.resolveSibling("libmydouyin_core.h").delete()
        val elf = providers.exec {
            commandLine(readelf, "-h", "-lW", "--dyn-syms", library)
        }.standardOutput.asText.get()
        check(Regex("""Type:\s+DYN""").containsMatchIn(elf) && "AArch64" in elf) { "Invalid Android TV core ELF" }
        val loads = elf.lineSequence().map { it.trim() }.filter { it.startsWith("LOAD ") }.toList()
        check(loads.isNotEmpty() && loads.all { it.endsWith("0x4000") }) { "Expected 16 KB LOAD alignment" }
        val prefix = "Java_dev_margbug_mydouyin_tv_core_CoreBridge_"
        val symbols = elf.lineSequence().filter { "GLOBAL" in it && "UND" !in it }
            .map { it.trim().substringAfterLast(' ') }.filter { it.startsWith("Java_") }.toSet()
        check(symbols == setOf(prefix+"startCore", prefix+"stopCore", prefix+"trimMemory")) { "Invalid JNI exports: $symbols" }
    }
}

tasks.matching { it.name.startsWith("merge") && it.name.endsWith("JniLibFolders") }.configureEach {
    dependsOn(buildTvCore)
}
