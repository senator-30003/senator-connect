package cat.narezany.senatorconnect.proto

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/** Общие тест-векторы протокола из protocol/testdata/vectors.json (подключены как test resources). */
private object VectorsResource {
    val root: JsonObject by lazy {
        val stream = requireNotNull(javaClass.classLoader?.getResourceAsStream("vectors.json")) {
            "vectors.json not found in test resources"
        }
        val text = stream.bufferedReader(Charsets.UTF_8).use { it.readText() }
        Json.parseToJsonElement(text).jsonObject
    }
}

private val vectorsRoot: JsonObject get() = VectorsResource.root

fun vectorSection(name: String): JsonObject = vectorsRoot.getValue(name).jsonObject

fun vectorFrame(type: String): JsonObject = vectorSection("frames").getValue(type).jsonObject

fun JsonObject.text(key: String): String = getValue(key).jsonPrimitive.content

fun JsonObject.number(key: String): Int = getValue(key).jsonPrimitive.int
