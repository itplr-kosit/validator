package org.kosit.validator.cmd;

import static org.assertj.core.api.Assertions.assertThat;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.TimeUnit;

import org.junit.jupiter.api.Test;

/**
 * Tests that the command line application prints the usage help only once (validator#248).
 *
 * <p>
 * The application installs Jansi, which writes to the file descriptors of the process and not to {@link System#out}, so
 * the help is only observable in a process of its own.
 * </p>
 */
class CommandLineApplicationHelpTest {

    private static final String USAGE = "Usage:";

    private record Run(int exitCode, String out, String err) {

        long usageCount() {
            return (this.out + this.err).lines().filter(l -> l.startsWith(USAGE)).count();
        }
    }

    private static Run runCli(final String... args) throws IOException, InterruptedException {
        final Path java = Paths.get(System.getProperty("java.home"), "bin", "java");
        final String classPath = System.getProperty("surefire.test.class.path", System.getProperty("java.class.path"));
        final List<String> command = new ArrayList<>(List.of(java.toString(), "-cp", classPath, CommandLineApplication.class.getName()));
        command.addAll(List.of(args));
        final Process process = new ProcessBuilder(command).start();
        process.getOutputStream().close();
        final String out = new String(process.getInputStream().readAllBytes(), StandardCharsets.UTF_8);
        final String err = new String(process.getErrorStream().readAllBytes(), StandardCharsets.UTF_8);
        assertThat(process.waitFor(60, TimeUnit.SECONDS)).isTrue();
        return new Run(process.exitValue(), out, err);
    }

    @Test
    void withoutAnyParameterTheHelpIsPrintedOnce() throws Exception {
        final Run run = runCli();

        assertThat(run.usageCount()).isEqualTo(1);
        assertThat(run.err()).contains("Missing required option").contains(USAGE);
        assertThat(run.out()).doesNotContain(USAGE);
    }

    @Test
    void anExplicitHelpRequestPrintsTheHelpOnce() throws Exception {
        final Run run = runCli("-?");

        assertThat(run.exitCode()).isZero();
        assertThat(run.usageCount()).isEqualTo(1);
    }
}
