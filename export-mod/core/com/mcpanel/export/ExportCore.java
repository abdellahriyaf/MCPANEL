package com.mcpanel.export;

import java.io.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.time.Instant;
import java.util.*;
import java.util.zip.*;

/** Writes the panel's export zip. No Minecraft or loader classes: every adapter uses this. Java 8. */
public final class ExportCore {
    /** One per version family and loader. Map keys are the fields of backend/internal/mc/registry.go. */
    public interface Adapter {
        String minecraftVersion();
        String loader();
        int dataVersion();
        List<String> mods();
        List<Map<String, Object>> items();
        List<Map<String, Object>> tabs();          // in game order
        List<Map<String, Object>> enchantments();
        List<Map<String, Object>> effects();
        List<Map<String, Object>> potions();
        byte[] icon(String itemId);                // square PNG up to 128 px, or null
    }

    public static void write(Adapter a, Path out) throws IOException {
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("format", 1);
        m.put("kind", "mcpanel-item-export");
        m.put("mcVersion", a.minecraftVersion());
        m.put("loader", a.loader());
        m.put("dataVersion", a.dataVersion());
        m.put("exportedAt", Instant.now().toString());
        m.put("mods", a.mods());
        Map<String, Object> r = new LinkedHashMap<>();
        List<Map<String, Object>> items = a.items();
        r.put("items", items);
        r.put("tabs", a.tabs());
        r.put("enchantments", a.enchantments());
        r.put("effects", a.effects());
        r.put("potions", a.potions());
        Path tmp = out.resolveSibling(out.getFileName() + ".part");
        try (ZipOutputStream z = new ZipOutputStream(Files.newOutputStream(tmp))) {
            put(z, "manifest.json", json(m));
            put(z, "registry.json", json(r));
            for (Map<String, Object> it : items) {
                String id = (String) it.get("id");
                String key = id.replaceFirst(":", ".");
                if (!key.matches("[a-z0-9_.-]{1,64}\\.[a-z0-9_.-]{1,96}")) continue; // panel refuses the name
                byte[] png = a.icon(id);
                if (png != null && png.length <= 64 << 10) put(z, "icons/" + key + ".png", png);
            }
        }
        Files.move(tmp, out, StandardCopyOption.REPLACE_EXISTING);
    }

    private static void put(ZipOutputStream z, String name, byte[] b) throws IOException {
        z.putNextEntry(new ZipEntry(name));
        z.write(b);
        z.closeEntry();
    }

    private static byte[] json(Object o) {
        StringBuilder s = new StringBuilder();
        add(s, o);
        return s.toString().getBytes(StandardCharsets.UTF_8);
    }

    private static void add(StringBuilder s, Object o) {
        if (o instanceof Map) {
            s.append('{');
            String sep = "";
            for (Map.Entry<?, ?> e : ((Map<?, ?>) o).entrySet()) {
                s.append(sep); add(s, e.getKey().toString()); s.append(':'); add(s, e.getValue()); sep = ",";
            }
            s.append('}');
        } else if (o instanceof List) {
            s.append('[');
            String sep = "";
            for (Object v : (List<?>) o) { s.append(sep); add(s, v); sep = ","; }
            s.append(']');
        } else if (o instanceof String) {
            s.append('"');
            for (char c : ((String) o).toCharArray()) {
                if (c == '"' || c == '\\') s.append('\\').append(c);
                else if (c < 0x20) s.append(String.format("\\u%04x", (int) c));
                else s.append(c);
            }
            s.append('"');
        } else {
            s.append(o);
        }
    }
}
