import java.util.ArrayList;
import java.util.List;

public class A {
    static volatile Object sink;
    public static void main(String[] args) throws Exception {
        List<Thread> ts = new ArrayList<>();
        for (int i = 0; i < 4; i++) {
            Thread t = new Thread(() -> { try { Thread.sleep(3000); } catch (InterruptedException e) { } });
            t.setDaemon(i % 2 == 0);
            t.start();
            ts.add(t);
        }
        long end = System.currentTimeMillis() + 2000;
        List<byte[]> keep = new ArrayList<>();
        while (System.currentTimeMillis() < end) {
            sink = new byte[64 * 1024];
            if (keep.size() < 200) keep.add(new byte[16 * 1024]);
        }
        for (Thread t : ts) t.join();
    }
}
