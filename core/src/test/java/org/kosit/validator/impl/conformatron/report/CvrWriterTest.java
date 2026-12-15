package org.kosit.validator.impl.conformatron.report;

import static org.assertj.core.api.Assertions.assertThat;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.nio.charset.StandardCharsets;
import java.util.Base64;
import java.net.URI;
import java.time.OffsetDateTime;
import java.time.ZoneOffset;
import java.util.List;
import java.util.stream.IntStream;

import javax.xml.XMLConstants;
import javax.xml.parsers.DocumentBuilderFactory;

import org.conformatron.api.model.action.CTActionType;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.kosit.validator.api.ScenarioSet;
import org.kosit.validator.TestHelper;
import org.kosit.validator.testdata.TestResources;
import org.kosit.validator.impl.conformatron.PipelineResults;
import org.kosit.validator.impl.conformatron.action.ApplyRulesAction;
import org.kosit.validator.impl.conformatron.action.ComputeConformanceAction;
import org.kosit.validator.impl.conformatron.action.PrepareRulesAction;
import org.kosit.validator.impl.conformatron.action.RetrieveArtifactsAction;
import org.kosit.validator.impl.conformatron.action.SelectScenarioAction;
import org.kosit.validator.impl.conformatron.action.SelectScenarioResult;
import org.kosit.validator.impl.conformatron.action.detectscen.DetectScenariosAction;
import org.kosit.validator.impl.conformatron.action.detectscen.DetectScenariosResult;
import org.kosit.validator.impl.conformatron.action.parsedoc.xml.ParseXmlAction;
import org.kosit.validator.impl.conformatron.action.parsedoc.xml.ParseXmlResult;
import org.kosit.validator.impl.conformatron.model.ConformanceTarget;
import org.kosit.validator.impl.conformatron.util.ScenarioXml;
import org.w3c.dom.Document;
import org.w3c.dom.Element;
import org.w3c.dom.NodeList;

/**
 * Tests the {@link CvrWriter} draft format: a completed run serializes with one report per step (and per rule set for
 * APPLY_RULES), a cancelled run still serializes as partial CVR (ADR-004 constraint 2).
 */
public class CvrWriterTest {

    private static final String NS = CvrWriter.NS_XVRL;

    private static final String NS_CVR = CvrWriter.NS_CVR;

    private ScenarioSet configuration;

    private final CvrWriter writer = new CvrWriter("KoSIT XML Validator (canonical pipeline)", "2.0.0-SNAPSHOT");

    @BeforeEach
    public void setup() {
        this.configuration = ScenarioSet.load(TestResources.Simple.SCENARIOS_WITH_SCH, TestResources.Simple.REPOSITORY_URI)
                .setResolvingStrategy(TestHelper.getTestResolvingStrategy()).build(TestHelper.getTestProcessor());
    }

    private PipelineResults runPipeline(final URI document) {
        final ParseXmlResult parsed = new ParseXmlAction().execute(TestHelper.read(document));
        if (!parsed.isSuccess()) {
            return new PipelineResults(parsed, null, null, null, null, null, null);
        }
        final DetectScenariosResult detected = new DetectScenariosAction(this.configuration.getScenarios(), TestHelper.getTestProcessor())
                .execute(parsed.getParsedSource());
        final SelectScenarioResult selected = new SelectScenarioAction().execute(detected.matches());
        final RetrieveArtifactsAction.RetrieveArtifactsResult retrieved = new RetrieveArtifactsAction(TestResources.Simple.REPOSITORY_URI,
                true).execute(selected.selected());
        final PrepareRulesAction.PrepareRulesResult prepared = new PrepareRulesAction(
                this.configuration.getScenarios().get(0).getRepository()).execute(retrieved.artifacts(), "test");
        final ApplyRulesAction.ApplyRulesActionResult applied = new ApplyRulesAction().execute(parsed.getParsedSource(),
                prepared.ruleSets());
        final ComputeConformanceAction.ComputeConformanceActionResult conformance = new ComputeConformanceAction().execute(applied.result(),
                List.of(ConformanceTarget.ofScenario(selected.selected())));
        return new PipelineResults(parsed, detected, selected, retrieved, prepared, applied, conformance);
    }

    private Document serialize(final URI document) throws Exception {
        final ByteArrayOutputStream out = new ByteArrayOutputStream();
        this.writer.write("test-document.xml", runPipeline(document), out);
        // CVR is a profile of XVRL: a report that does not validate against it is not a CVR report
        CvrAssert.assertValidCvr("test-document.xml", out.toByteArray());

        final DocumentBuilderFactory factory = DocumentBuilderFactory.newInstance();
        factory.setNamespaceAware(true);
        factory.setFeature(XMLConstants.FEATURE_SECURE_PROCESSING, true);
        // well-formedness is the first assertion: parsing fails on broken output
        return factory.newDocumentBuilder().parse(new ByteArrayInputStream(out.toByteArray()));
    }

    private static List<Element> reports(final Document cvr) {
        final NodeList nodes = cvr.getElementsByTagNameNS(NS, "report");
        return IntStream.range(0, nodes.getLength()).mapToObj(i -> (Element) nodes.item(i)).toList();
    }

    private static String creator(final Element report) {
        return ((Element) report.getElementsByTagNameNS(NS, "creator").item(0)).getAttribute("name");
    }

    @Test
    public void testTimestampAlwaysCarriesSeconds() {
        // the bug this guards against only appears when the seconds happen to be zero, so it needs a fixed moment:
        // OffsetDateTime.toString() drops them, and xs:dateTime rejects the result
        final OffsetDateTime onTheMinute = OffsetDateTime.of(2026, 8, 31, 15, 48, 0, 0, ZoneOffset.ofHours(2));

        assertThat(CvrWriter.timestamp(onTheMinute)).isEqualTo("2026-08-31T15:48:00+02:00");
        assertThat(CvrWriter.timestamp(onTheMinute.withSecond(7))).isEqualTo("2026-08-31T15:48:07+02:00");
    }

    @Test
    public void testCompletedRunSerializesOneReportPerStepExecution() throws Exception {
        final Document cvr = serialize(TestResources.Simple.SIMPLE_VALID);
        final Element root = cvr.getDocumentElement();

        assertThat(root.getLocalName()).isEqualTo("reports");
        assertThat(root.getAttributeNS(NS_CVR, "conformant")).isEqualTo("true");
        assertThat(root.getAttributeNS(NS_CVR, "status")).isEqualTo("COMPLETED");
        // document by reference only — no checksum attributes in the root metadata
        final Element document = (Element) root.getElementsByTagNameNS(NS, "document").item(0);
        assertThat(document.getAttribute("href")).isEqualTo("test-document.xml");
        assertThat(document.getAttributeNS(NS_CVR, "checksum")).isEmpty();
        // the document hash is context of the detection, not one of its messages
        final Element parseReport = reports(cvr).get(0);
        final Element hash = (Element) parseReport.getElementsByTagNameNS(NS_CVR, "hash").item(0);
        assertThat(hash.getAttributeNS(NS_CVR, "algorithm")).isEqualTo("SHA-512");
        assertThat(hash.getTextContent()).matches("[0-9a-f]{128}");
        assertThat(parseReport.getElementsByTagNameNS(NS, "context").getLength()).isEqualTo(1);
        // exactly one message is left: the document itself
        final NodeList messages = parseReport.getElementsByTagNameNS(NS, "message");
        assertThat(messages.getLength()).isEqualTo(1);
        final Element payloadMessage = (Element) messages.item(0);
        // D14: the payload is found by cvr:encoding in the report of its step, not by an identifier
        assertThat(payloadMessage.hasAttributeNS(XMLConstants.XML_NS_URI, "id")).isFalse();
        assertThat(payloadMessage.getAttributeNS(NS_CVR, "mime-type")).isEqualTo("application/xml");
        // UTF-8 XML goes in as a DOM fragment, and then the source encoding says nothing worth writing
        assertThat(payloadMessage.getAttributeNS(NS_CVR, "encoding")).isEqualTo(CvrWriter.ENCODING_DOM);
        assertThat(payloadMessage.hasAttributeNS(NS_CVR, "source-encoding")).isFalse();
        // the parsed document is embedded as element content, not as escaped text
        assertThat(payloadMessage.getElementsByTagName("*").getLength()).isGreaterThan(0);
        // a statement that the step ran carries neither a code nor a severity — both would suggest a finding
        final Element parseDetection = (Element) parseReport.getElementsByTagNameNS(NS, "detection").item(0);
        assertThat(parseDetection.hasAttribute("code")).isFalse();
        assertThat(parseDetection.hasAttribute("severity")).isFalse();
        // 7 steps + APPLY_RULES twice (xsd + schematron rule set) = 9 reports, the decision last
        assertThat(reports(cvr)).extracting(CvrWriterTest::creator).containsExactly(CTActionType.PARSE_DOCUMENT.getName(),
                CTActionType.DETECT_SCENARIOS.getName(), CTActionType.SELECT_SCENARIO.getName(), CTActionType.RETRIEVE_ARTIFACTS.getName(),
                CTActionType.PREPARE_RULES.getName(), CTActionType.APPLY_RULES.getName(), CTActionType.APPLY_RULES.getName(),
                CTActionType.COMPUTE_CONFORMANCE.getName(), CTActionType.DECISION_RECOMMENDATION.getName());
        // the verdict is an attribute a consumer reads without parsing text, and an accepted run carries no error band
        final Element verdict = (Element) reports(cvr).get(8).getElementsByTagNameNS(NS, "detection").item(0);
        assertThat(verdict.getAttributeNS(NS_CVR, "decision")).isEqualTo("ACCEPT");
        assertThat(verdict.hasAttribute("severity")).isFalse();
        // the APPLY_RULES reports carry the rule set identity
        final Element schematronReport = reports(cvr).get(6);
        final Element schema = (Element) schematronReport.getElementsByTagNameNS(NS, "schema").item(0);
        assertThat(schema.getAttribute("href")).isEqualTo("simple.sch");
        // XVRL has no "language" attribute — the rule language is stated by its namespace, and it is required
        assertThat(schema.getAttribute("schematypens")).isEqualTo(CvrWriter.SCHEMATYPENS_SCHEMATRON);
        assertThat(schema.getAttributeNS(NS_CVR, "phase")).isEqualTo("#ALL");
    }

    @Test
    public void testNonUtf8SourceIsEmbeddedAsBase64() throws Exception {
        final Document cvr = serialize(TestResources.Simple.SIMPLE_LATIN1);

        final NodeList messages = reports(cvr).get(0).getElementsByTagNameNS(NS, "message");
        final Element payloadMessage = (Element) messages.item(0);
        // transcoding into the UTF-8 report would lose the original bytes, so the source travels base64
        assertThat(payloadMessage.getAttributeNS(NS_CVR, "encoding")).isEqualTo(CvrWriter.ENCODING_BASE64);
        assertThat(payloadMessage.getAttributeNS(NS_CVR, "source-encoding")).isEqualTo("ISO-8859-1");
        assertThat(payloadMessage.getElementsByTagName("*").getLength()).isZero();
        final byte[] decoded = Base64.getMimeDecoder().decode(payloadMessage.getTextContent());
        assertThat(new String(decoded, StandardCharsets.ISO_8859_1)).contains("encoding=\"ISO-8859-1\"").contains("Maßnahme");
    }

    @Test
    public void testScenarioDetectionsCarryIdAndLocation() throws Exception {
        final Document cvr = serialize(TestResources.Simple.SIMPLE_VALID);

        final Element detectReport = reports(cvr).get(1);
        final Element detection = (Element) detectReport.getElementsByTagNameNS(NS, "detection").item(0);
        assertThat(detection.getAttributeNS(NS_CVR, "scenario-id")).isEqualTo("Simple");
        // severity is omitted for scenario detection, the code would only restate the creator
        assertThat(detection.hasAttribute("severity")).isFalse();
        assertThat(detection.hasAttribute("code")).isFalse();
        // the location points into the scenario configuration so the scenario can be looked up
        final Element location = (Element) detection.getElementsByTagNameNS(NS, "location").item(0);
        assertThat(location.getAttribute("xpath")).isEqualTo("/*:scenarios/*:scenario[*:name='Simple']");
    }

    @Test
    public void testSelectedScenarioIsEmbeddedInFull() throws Exception {
        final Document cvr = serialize(TestResources.Simple.SIMPLE_VALID);

        final Element selectReport = reports(cvr).get(2);
        final NodeList messages = selectReport.getElementsByTagNameNS(NS, "message");
        assertThat(messages.getLength()).isEqualTo(2);
        final Element scenarioMessage = (Element) messages.item(1);
        assertThat(scenarioMessage.hasAttributeNS(XMLConstants.XML_NS_URI, "id")).isFalse();
        // scenario configurations are UTF-8 by definition, so the scenario is always embedded as a DOM fragment
        assertThat(scenarioMessage.getAttributeNS(NS_CVR, "encoding")).isEqualTo(CvrWriter.ENCODING_DOM);
        final Element scenario = (Element) scenarioMessage.getElementsByTagName("*").item(0);
        assertThat(scenario.getLocalName()).isEqualTo("scenario");
        assertThat(scenario.getElementsByTagNameNS(ScenarioXml.NS_SCENARIOS, "name").item(0).getTextContent()).isEqualTo("Simple");
    }

    @Test
    public void testFindingsAppearWithDigestAndCodes() throws Exception {
        final Document cvr = serialize(TestResources.Simple.SCHEMATRON_INVALID);

        assertThat(cvr.getDocumentElement().getAttributeNS(NS_CVR, "conformant")).isEqualTo("false");
        final Element schematronReport = reports(cvr).get(6);
        final Element digest = (Element) schematronReport.getElementsByTagNameNS(NS, "digest").item(0);
        assertThat(digest.getAttribute("valid")).isEqualTo("false");
        assertThat(digest.getAttribute("error-count")).isEqualTo("1");
        assertThat(digest.getAttribute("error-codes")).isEqualTo("content-1");
    }

    @Test
    public void testCancelledRunStillSerializesAsPartialCvr() throws Exception {
        final Document cvr = serialize(TestResources.Simple.NOT_WELLFORMED);
        final Element root = cvr.getDocumentElement();

        assertThat(root.getAttributeNS(NS_CVR, "status")).isEqualTo("CANCELLED");
        assertThat(root.getAttributeNS(NS_CVR, "conformant")).isEqualTo("false");
        // only the executed step is reported — plus the decision, which always runs and rejects a cancelled run
        assertThat(reports(cvr)).extracting(CvrWriterTest::creator).containsExactly("parse-document", "decision-recommendation");
        final Element verdict = (Element) reports(cvr).get(1).getElementsByTagNameNS(NS, "detection").item(0);
        assertThat(verdict.getAttributeNS(NS_CVR, "decision")).isEqualTo("REJECT");
        // failed content is never echoed into the report (injection safety)
        final NodeList messages = cvr.getElementsByTagNameNS(NS, "message");
        for (int i = 0; i < messages.getLength(); i++) {
            assertThat(((Element) messages.item(i)).getAttributeNS(NS_CVR, "mime-type")).isEmpty();
        }
        final Element digest = (Element) cvr.getElementsByTagNameNS(NS, "digest").item(0);
        assertThat(digest.getAttribute("valid")).isEqualTo("false");
        assertThat(digest.getAttribute("error-count")).isEqualTo("1");
        // one detection already states its severity, so the digest does not repeat it
        assertThat(digest.hasAttribute("worst")).isFalse();
    }
}
