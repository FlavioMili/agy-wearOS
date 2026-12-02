package dev.agywatch.shared

import kotlinx.serialization.encodeToString
import org.junit.Assert.assertEquals
import org.junit.Test

class ModelsTest {

    @Test
    fun decodesGoDaemonWebSocketEnvelope() {
        val rawFromGo = """
            {
              "type": "agent_state",
              "state": {
                "runningCount": 1,
                "blockedCount": 1,
                "sessions": [
                  {
                    "conversationId": "conv-alpha-01",
                    "workspaceName": "agy-watch",
                    "workspacePath": "/home/dev/agy-watch",
                    "status": "BLOCKED",
                    "lastToolName": "run_command",
                    "updatedAtUnixMs": 1733085509000,
                    "pendingApproval": {
                      "requestId": "req_9f8e7d6c",
                      "conversationId": "conv-alpha-01",
                      "workspaceName": "agy-watch",
                      "toolName": "run_command",
                      "summary": "rm -rf build && make release",
                      "createdAtUnixMs": 1733085509000,
                      "expiresAtUnixMs": 1733085799000
                    }
                  }
                ],
                "pendingApprovals": [
                  {
                    "requestId": "req_9f8e7d6c",
                    "conversationId": "conv-alpha-01",
                    "workspaceName": "agy-watch",
                    "toolName": "run_command",
                    "summary": "rm -rf build && make release",
                    "createdAtUnixMs": 1733085509000,
                    "expiresAtUnixMs": 1733085799000
                  }
                ],
                "lastEvent": "BLOCKED",
                "updatedAtUnixMs": 1733085509000
              }
            }
        """.trimIndent()

        val env = AgyJson.decodeFromString<WsEnvelope>(rawFromGo)
        assertEquals("agent_state", env.type)
        assertEquals(1, env.state?.blockedCount)
        assertEquals("run_command", env.state?.pendingApprovals?.first()?.toolName)

        val decisionJson = AgyJson.encodeToString(
            ApprovalDecision(
                requestId = "req_9f8e7d6c",
                conversationId = "conv-alpha-01",
                decision = "allow",
            ),
        )
        val decodedDecision = AgyJson.decodeFromString<ApprovalDecision>(decisionJson)
        assertEquals("allow", decodedDecision.decision)
    }
}
