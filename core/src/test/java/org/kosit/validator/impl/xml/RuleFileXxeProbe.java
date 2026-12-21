package org.kosit.validator.impl.xml;

import java.net.URI;
import java.nio.file.Path;
import java.util.List;
import java.util.Locale;

import javax.xml.transform.stream.StreamSource;

import org.conformatron.api.model.detection.CTDetection;
import org.kosit.schematron.ContentRepository;
import org.kosit.schematron.XsltRuleSet;
import org.kosit.schematron.resolve.ResolvingMode;
import org.kosit.validator.TestHelper;
import org.kosit.validator.impl.ConformanceValidation;
import org.kosit.validator.impl.conformatron.ConformanceValidationResult;
import org.kost.validator.api.saxon.ProcessorProvider;

import net.sf.saxon.s9api.Processor;
import net.sf.saxon.s9api.XdmDestination;
import net.sf.saxon.s9api.XsltTransformer;

/**
 * The first thing a fresh JVM does in {@link RuleFileXxeTest}: loads one rule file and prints what came of it. It has
 * to be the first parse of the JVM, because a rule file used to be protected against XXE only once the JVM had parsed
 * something with the hardened processor (#236).
 * <p>
 * Arguments: the folder with the reproduction files, the artifact in its subfolder {@code repo}, and either
 * {@code adhoc} for a run like the one of the CLI, or a resolving mode and a Schematron compiler id to load the
 * artifact through a content repository. A resolving mode prefixed with {@code own-} uses a processor of its own,
 * without the hardening of {@link ProcessorProvider}, as a library user may bring one.
 * </p>
 *
 * @author Andreas Schmitz
 */
public final class RuleFileXxeProbe {

    /** The prefix of a resolving mode for a processor of its own. */
    static final String OWN = "own-";

    /**
     * The prefix of a resolving mode for a processor of its own whose resolver answers nothing, so that Saxon falls
     * back to its direct resolution.
     */
    static final String OWN_NULL = "own-null-";

    /** Instead of a resolving mode: a run like the one of the CLI. */
    static final String ADHOC = "adhoc";

    public static void main(final String[] args) {
        final Path files = Path.of(args[0]);
        final URI repo = files.resolve("repo").toUri();
        final URI artifact = repo.resolve(args[1]);
        try {
            if (ADHOC.equals(args[2])) {
                final ConformanceValidationResult result = ConformanceValidation
                        .adHoc(ProcessorProvider.getProcessor(), List.of(artifact), repo, false)
                        .validate(TestHelper.read(files.resolve("in.xml").toUri()));
                for (final CTDetection detection : result.getAllDetections()) {
                    System.out.println(detection.getAsString(Locale.ROOT));
                }
            } else {
                final boolean ownNull = args[2].startsWith(OWN_NULL);
                final boolean own = ownNull || args[2].startsWith(OWN);
                final Processor processor = own ? new Processor(false) : ProcessorProvider.getProcessor();
                if (ownNull) {
                    processor.getUnderlyingConfiguration().setResourceResolver(request -> null);
                }
                final String mode = args[2].substring(ownNull ? OWN_NULL.length() : own ? OWN.length() : 0);
                final ContentRepository repository = new ContentRepository(processor, ResolvingMode.valueOf(mode).getStrategy(), repo);
                // loaded for a run, as the pipeline does, with the resolver the rule set runs with
                final XsltRuleSet rules = args[1].endsWith(".xsl") ? repository.loadXsltRuleSet(URI.create(args[1]))
                        : repository.loadSchematronRuleSet(args[3], URI.create(args[1]));
                final XsltTransformer transformer = rules.load();
                transformer.setSource(new StreamSource(files.resolve("in.xml").toFile()));
                final XdmDestination destination = new XdmDestination();
                transformer.setDestination(destination);
                transformer.transform();
                System.out.println("LOADED: " + destination.getXdmNode().getStringValue());
            }
        } catch (final Exception e) {
            Throwable t = e;
            final StringBuilder message = new StringBuilder("REJECTED:");
            while (t != null) {
                message.append(' ').append(t.getMessage());
                t = t.getCause();
            }
            System.out.println(message);
        }
    }

    private RuleFileXxeProbe() {
    }
}
