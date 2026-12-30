package com.mcpanel.bridge;

import com.google.gson.JsonArray;
import com.google.gson.JsonObject;
import net.fabricmc.api.ModInitializer;
import net.fabricmc.fabric.api.event.lifecycle.v1.ServerTickEvents;
import net.minecraft.SharedConstants;
import net.minecraft.server.MinecraftServer;
import net.minecraft.server.network.ServerPlayerEntity;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.time.Instant;
import java.util.concurrent.atomic.AtomicBoolean;

/** Read-only Fabric telemetry sender. It has no command or mutation channel. */
public final class McpanelBridge implements ModInitializer {
    private static final Logger LOGGER = LoggerFactory.getLogger("mcpanel-bridge");
    private static final int SEND_EVERY_TICKS = 100;
    private static final AtomicBoolean SENDING = new AtomicBoolean(false);
    private static final HttpClient HTTP = HttpClient.newBuilder()
            .connectTimeout(Duration.ofSeconds(3))
            .followRedirects(HttpClient.Redirect.NEVER)
            .build();

    private String token;
    private String serverId;
    private URI endpoint;
    private long ticks;

    @Override
    public void onInitialize() {
        token = System.getenv("MCPANEL_BRIDGE_TOKEN");
        serverId = System.getenv("MCPANEL_SERVER_ID");
        String configuredEndpoint = System.getenv("MCPANEL_BRIDGE_URL");
        if (token == null || token.length() < 32 || token.length() > 256 || serverId == null || !serverId.matches("[a-z0-9][a-z0-9-]{0,31}")) {
            LOGGER.warn("Bridge disabled: provide MCPANEL_BRIDGE_TOKEN (32+ chars) and MCPANEL_SERVER_ID");
            return;
        }
        try {
            endpoint = URI.create(configuredEndpoint == null || configuredEndpoint.isBlank()
                    ? "http://127.0.0.1:8081/internal/bridge/v1/heartbeat" : configuredEndpoint);
            validateEndpoint(endpoint);
        } catch (Exception e) {
            LOGGER.error("Bridge disabled: invalid or unsafe MCPANEL_BRIDGE_URL");
            token = null;
            return;
        }
        ServerTickEvents.END_SERVER_TICK.register(server -> {
            ticks++;
            if (ticks % SEND_EVERY_TICKS == 0) send(server);
        });
        LOGGER.info("Minecraft Control Panel bridge enabled for server id {}", serverId);
    }

    private static void validateEndpoint(URI uri) {
        if (uri.getHost() == null || uri.getUserInfo() != null || uri.getFragment() != null
                || uri.getQuery() != null || !"/internal/bridge/v1/heartbeat".equals(uri.getPath())) {
            throw new IllegalArgumentException("invalid bridge endpoint");
        }
        String host = uri.getHost();
        boolean loopback = host.equalsIgnoreCase("localhost") || host.equals("127.0.0.1") || host.equals("::1");
        if (!loopback || !("http".equalsIgnoreCase(uri.getScheme()) || "https".equalsIgnoreCase(uri.getScheme()))) {
            throw new IllegalArgumentException("bridge endpoint must use localhost or a loopback IP and HTTP(S)");
        }
    }

    private void send(MinecraftServer server) {
        if (token == null || !SENDING.compareAndSet(false, true)) return;
        try {
            JsonObject payload = snapshot(server);
            HttpRequest request = HttpRequest.newBuilder(endpoint)
                    .timeout(Duration.ofSeconds(4))
                    .header("Authorization", "Bearer " + token)
                    .header("Content-Type", "application/json")
                    .header("Accept", "application/json")
                    .POST(HttpRequest.BodyPublishers.ofString(payload.toString(), StandardCharsets.UTF_8))
                    .build();
            HTTP.sendAsync(request, HttpResponse.BodyHandlers.discarding())
                    .whenComplete((response, error) -> {
                        SENDING.set(false);
                        if (error != null) LOGGER.debug("Bridge heartbeat failed: {}", error.toString());
                        else if (response.statusCode() < 200 || response.statusCode() >= 300)
                            LOGGER.warn("Bridge heartbeat rejected (HTTP {})", response.statusCode());
                    });
        } catch (Exception e) {
            SENDING.set(false);
            LOGGER.warn("Bridge heartbeat could not be prepared");
        }
    }

    private JsonObject snapshot(MinecraftServer server) {
        JsonObject root = new JsonObject();
        root.addProperty("protocol", 1);
        root.addProperty("serverId", serverId);
        root.addProperty("minecraftVersion", SharedConstants.getGameVersion().getName());
        root.addProperty("sentAt", Instant.now().toString());
        root.addProperty("ticks", ticks);
        root.addProperty("online", server.getPlayerManager().getCurrentPlayerCount());
        root.addProperty("maxPlayers", server.getMaxPlayerCount());
        JsonArray players = new JsonArray();
        for (ServerPlayerEntity player : server.getPlayerManager().getPlayerList()) {
            JsonObject p = new JsonObject();
            p.addProperty("uuid", player.getUuidAsString());
            p.addProperty("name", player.getGameProfile().getName());
            p.addProperty("dimension", player.getWorld().getRegistryKey().getValue().toString());
            p.addProperty("x", player.getX());
            p.addProperty("y", player.getY());
            p.addProperty("z", player.getZ());
            p.addProperty("health", player.getHealth());
            p.addProperty("food", player.getHungerManager().getFoodLevel());
            p.addProperty("xpLevel", player.experienceLevel);
            players.add(p);
        }
        root.add("players", players);
        return root;
    }
}
